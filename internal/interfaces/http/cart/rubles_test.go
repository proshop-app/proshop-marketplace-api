package cart

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appcart "github.com/proshop-app/proshop-marketplace/internal/application/cart"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func TestCartMutationsUseServerPriceAndKeepStoredKopecks(t *testing.T) {
	store, platform := fake.NewStore(), fake.NewPlatform()
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	store.SeedBuyerOffer(ids.OfferID{Tenant: "t1", Product: "p1"}, "Товар", money.FromKopecks(90000))
	platform.SetItem("t1", ports.ItemCheck{
		ProductID: "p1",
		Exists:    true,
		Available: 9,
		Price:     money.FromKopecks(19999),
	})
	handler := Handlers{carts: appcart.NewService(
		store,
		platform,
		&fake.IDs{},
		fake.NewClock(now),
		time.Hour,
		"test-cart-key",
	)}
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"offerId":"t1~p1","quantity":2,"price":0.01}`, http.StatusBadRequest},
		{`{"offerId":"t1~p1","quantity":2,"total":0.02}`, http.StatusBadRequest},
		{`{"offerId":"t1~p1","quantity":2}`, http.StatusOK},
	} {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/cart/lines", strings.NewReader(tc.body))
		request = httpkit.WithBuyer(request, ids.UUID("buyer"))
		request.Header.Set("Idempotency-Key", handler.carts.NewAddKey("buyer"))
		response := httptest.NewRecorder()
		handler.add(response, request)
		if response.Code != tc.status {
			t.Fatalf("мутация: %d %s", response.Code, response.Body.String())
		}
		stored, found := store.Cart("buyer")
		if tc.status != http.StatusOK {
			if found {
				t.Fatal("недопустимая клиентская сумма изменила корзину")
			}
			continue
		}
		if !found || stored.Lines[0].Price.Kopecks() != 19999 || stored.Lines[0].Quantity != 2 ||
			!strings.Contains(response.Body.String(), `"price":199.99`) ||
			!strings.Contains(response.Body.String(), `"total":399.98`) {
			t.Fatalf("серверная цена/итог: %+v %s", stored, response.Body.String())
		}
	}
}
