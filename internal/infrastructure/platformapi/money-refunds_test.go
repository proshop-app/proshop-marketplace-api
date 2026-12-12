package platformapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/platformapi"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

type projectionRequest struct {
	method string
	path   string
	token  string
	body   moneyrefund.Projection
	err    error
}

func TestMoneyRefundProjectionContract(t *testing.T) {
	const path = "/api/v1/internal/marketplace/tenants/t1/orders/o1/money-refund-projection"
	for _, status := range []int{http.StatusNoContent, http.StatusConflict, http.StatusNotFound} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			requests := make(chan projectionRequest, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				request := projectionRequest{
					method: r.Method,
					path:   r.URL.Path,
					token:  r.Header.Get(platformapi.HeaderToken),
				}
				request.err = json.NewDecoder(r.Body).Decode(&request.body)
				requests <- request
				w.WriteHeader(status)
			}))
			defer server.Close()
			client := platformapi.New(platformapi.Config{
				BaseURL: server.URL,
				Token:   "test-token",
				Timeout: time.Second,
			})
			address := moneyrefund.Address{TenantID: "t1", OrderID: "o1"}
			body := moneyrefund.Projection{GroupID: "t1", GroupVersion: 2}
			err := client.PutMoneyRefundProjection(context.Background(), address, body)
			switch status {
			case http.StatusNoContent:
				if err != nil {
					t.Fatal(err)
				}
			case http.StatusConflict:
				if errs.CodeOf(err) != errs.Conflict {
					t.Fatal("ожидался конфликт версии", err)
				}
			case http.StatusNotFound:
				if errs.CodeOf(err) != errs.NotFound {
					t.Fatal("ожидался ненайденный адрес", err)
				}
			}
			got := <-requests
			if got.err != nil || got.path != path || got.method != http.MethodPut || got.token == "" ||
				got.body.GroupVersion != 2 || got.body.GroupID != "t1" {
				t.Fatal("PUT не соответствует контракту магазина")
			}
		})
	}
}
