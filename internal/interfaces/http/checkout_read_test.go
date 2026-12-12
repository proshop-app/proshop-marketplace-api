package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	appdelivery "github.com/proshop-app/proshop-marketplace/internal/application/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	httpcheckout "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout"
	httpdelivery "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	httporder "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/order"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type checkoutReadResponse struct {
	Items  []json.RawMessage       `json:"items"`
	Issues []appcheckout.ReadIssue `json:"issues"`
	Next   string                  `json:"next"`
	Error  httpkit.ErrorDetail     `json:"error"`
}

func TestUnreadableCheckoutListHTTP(t *testing.T) {
	const (
		id    ids.UUID = "f0000000-0000-4000-8000-000000000001"
		owner ids.UUID = "f0000000-0000-4000-8000-000000000002"
		other ids.UUID = "f0000000-0000-4000-8000-000000000003"
	)
	store := fake.NewStore()
	awaitingSince := time.Date(2026, time.October, 23, 10, 0, 0, 123456000, time.UTC)
	clock := fake.NewClock(awaitingSince.Add(time.Hour))
	service := appcheckout.NewService(store, nil, nil, nil, &fake.IDs{}, clock, appcheckout.Config{})
	handlers := httporder.New(httporder.Dependencies{
		Scenarios: service,
	})
	checkoutHandlers := httpcheckout.New(httpcheckout.Dependencies{Scenarios: service})
	state := checkout.State{
		ID:             id,
		BuyerID:        owner,
		IdempotencyKey: "unreadable",
		Status:         checkout.StatusAwaitingPayment,
		Groups: []checkout.Group{{
			TenantID:      "t1",
			OrderID:       "order",
			Status:        checkout.GroupAwaitingPayment,
			AwaitingSince: awaitingSince,
		}},
	}
	if err := store.Do(context.Background(), func(ctx context.Context, tx ports.Tx) error {
		return tx.Checkouts().Add(ctx, checkout.Restore(state))
	}); err != nil {
		t.Fatal(err)
	}
	store.FailCheckoutRead(id, "t1", errors.New("приватная ошибка разбора"))

	code, panel := callCheckoutRead(t, handlers.OperatorList, "?stuck=true", "", id)
	if code != http.StatusOK || len(panel.Items) != 0 || panel.Next == "" || len(panel.Issues) != 1 {
		t.Fatalf("панель не показала признак ошибки: %d %+v", code, panel)
	}
	issue := panel.Issues[0]
	if issue.CheckoutID != id || issue.TenantID != "t1" || issue.Reason != checkout.ReadGroup {
		t.Fatalf("неожиданные данные о покупке: %+v", issue)
	}
	code, next := callCheckoutRead(t, handlers.OperatorList, "?stuck=true&after="+url.QueryEscape(panel.Next), "", id)
	if code != http.StatusOK || next.Next != "" || len(next.Issues) != 0 {
		t.Fatalf("курсор повторил уже прочитанную покупку: %d %+v", code, next)
	}
	code, old := callCheckoutRead(t, handlers.OperatorList, "?stuck=true&after="+string(id), "", id)
	if code != http.StatusBadRequest || old.Error.Code != httpkit.ErrInvalidQuery.Key() {
		t.Fatalf("курсор зависших из одного ID: %d %+v", code, old)
	}
	code, cabinet := callCheckoutRead(t, handlers.Orders, "", owner, id)
	if code != http.StatusOK || cabinet.Next != string(id) || len(cabinet.Items) != 0 || len(cabinet.Issues) != 0 {
		t.Fatalf("кабинет показал повреждённую покупку или потерял курсор: %d %+v", code, cabinet)
	}
	code, one := callCheckoutRead(t, checkoutHandlers.Get, "", owner, id)
	if code != http.StatusInternalServerError || one.Error.Code != checkout.ErrUnreadable.Key() ||
		one.Error.Message != checkout.ErrUnreadable.Message() {
		t.Fatalf("ответ на чтение одной покупки: %d %+v", code, one)
	}
	code, foreign := callCheckoutRead(t, checkoutHandlers.Get, "", other, id)
	if code != http.StatusNotFound || foreign.Error.Code != checkout.ErrNotFound.Key() {
		t.Fatalf("ответ на чтение чужой покупки: %d %+v", code, foreign)
	}
	delivery := httpdelivery.New(httpdelivery.Dependencies{
		Directory: appdelivery.NewService(store, nil, nil, appdelivery.Config{}),
		Checkouts: service,
	})
	code, points := callCheckoutRead(t, delivery.CheckoutPickupPoints, "?carrier=cdek&city=City", owner, id)
	if code != http.StatusInternalServerError || points.Error.Code != checkout.ErrUnreadable.Key() {
		t.Fatalf("ответ на чтение пунктов выдачи покупки: %d %+v", code, points)
	}
	code, foreign = callCheckoutRead(t, delivery.CheckoutPickupPoints, "?carrier=cdek&city=City", other, id)
	if code != http.StatusNotFound || foreign.Error.Code != checkout.ErrNotFound.Key() {
		t.Fatalf("ответ на чтение пунктов выдачи чужой покупки: %d %+v", code, foreign)
	}
}

func callCheckoutRead(
	t *testing.T,
	handler http.HandlerFunc,
	query string,
	buyer, id ids.UUID,
) (int, checkoutReadResponse) {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, "/"+query, nil)
	request.SetPathValue("checkoutId", string(id))
	request = httpkit.WithBuyer(request, buyer)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	var body checkoutReadResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(recorder.Body.String(), "приватная ошибка разбора") {
		t.Fatal("ответ содержит внутреннюю ошибку")
	}
	return recorder.Code, body
}
