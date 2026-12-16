package consoleapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/consoleapi"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

type call struct {
	path  string
	token string
	body  map[string]any
}

func console(t *testing.T, status int, reply string) (*consoleapi.Client, *[]call) {
	t.Helper()
	calls := &[]call{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		received := call{path: r.URL.Path, token: r.Header.Get("x-internal-token")}
		if err := json.Unmarshal(raw, &received.body); err != nil {
			t.Error(err)
		}
		*calls = append(*calls, received)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(server.Close)
	return consoleapi.New(consoleapi.Config{BaseURL: server.URL + "/", Token: "token"}), calls
}

func TestCommandsFollowConsoleContract(t *testing.T) {
	client, calls := console(t, http.StatusOK, `{"ok":true,"status":200,"data":null}`)
	ctx := context.Background()
	hold := ports.AdHold{
		Reference:   "ref",
		TenantID:    "t1",
		Amount:      money.FromKopecks(140000),
		Description: "Реклама",
		EndsOn:      "2026-12-27",
		WeekPrice:   money.FromKopecks(70000),
	}
	if err := errors.Join(
		client.Hold(ctx, hold),
		client.Capture(ctx, "ref"),
		client.Release(ctx, "ref"),
		client.Refund(ctx, "ref", money.FromKopecks(70000)),
	); err != nil {
		t.Fatal(err)
	}
	paths := []string{"", "/ref/capture", "/ref/release", "/ref/refund"}
	if len(*calls) != len(paths) {
		t.Fatal(*calls)
	}
	for i, got := range *calls {
		if got.path != "/api/v1/internal/balance/holds"+paths[i] || got.token != "token" {
			t.Fatal(got)
		}
	}
	first := (*calls)[0].body
	if first["reference"] != "ref" || first["tenantId"] != "t1" || first["amount"] != 140000.0 ||
		first["weekPrice"] != 70000.0 || first["endsOn"] != "2026-12-27" || first["description"] != "Реклама" {
		t.Fatal(first)
	}
	if (*calls)[3].body["amount"] != 70000.0 {
		t.Fatal((*calls)[3].body)
	}
}

func TestRefusals(t *testing.T) {
	ctx := context.Background()
	client, _ := console(
		t,
		http.StatusConflict,
		`{"ok":false,"status":409,"code":"BALANCE_INSUFFICIENT","data":{"available":50000,"missing":20000}}`,
	)
	var funds *promotion.FundsError
	if err := client.Hold(ctx, ports.AdHold{}); !errors.As(err, &funds) || funds.Missing.Kopecks() != 20000 {
		t.Fatal(err)
	}
	client, _ = console(t, http.StatusNotFound, `{"ok":false,"status":404,"code":"BALANCE_SHOP_UNKNOWN"}`)
	if err := client.Hold(ctx, ports.AdHold{}); !errors.Is(err, promotion.ErrAccountMissing) {
		t.Fatal(err)
	}
	// Непонятный отказ повторяется: решение по заявке уже записано, деньги нельзя бросить.
	for status, reply := range map[int]string{
		http.StatusUnauthorized: `{"code":"SERVICE_TOKEN_INVALID"}`,
		http.StatusConflict:     `{"code":"BALANCE_HOLD_CONFLICT"}`,
		http.StatusBadGateway:   `<html>`,
	} {
		client, _ = console(t, status, reply)
		err := client.Capture(ctx, "ref")
		if !errors.Is(err, consoleapi.ErrUnavailable) || errs.RetryKindOf(err) != errs.RetryTransient {
			t.Fatal(status, err)
		}
	}
}
