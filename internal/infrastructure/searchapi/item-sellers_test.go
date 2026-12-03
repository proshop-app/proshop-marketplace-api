package searchapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

func TestItemSellersContract(t *testing.T) {
	query := ports.ItemSellersQuery{
		ItemID:          "42",
		ExcludeTenantID: "own",
		After:           "before",
		Limit:           1,
	}
	var calls atomic.Int32
	token := strings.Repeat("m", 32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != apiPath+"/items/sellers" ||
			r.Header.Get("X-Admin-Id") != token {
			t.Error("служебный маршрут или авторизация", r.Method, r.URL.Path)
		}
		var request itemSellersRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request != itemSellersRequest(query) {
			t.Errorf("запрос: %+v, %v", request, err)
		}
		reply := `{"shops":[{"tenantId":"other","productId":"p2","sellerSlug":"other","sellerName":"Магазин",` +
			`"minPrice":12345,"inStock":true}],"nextAfter":"other"}`
		_, _ = w.Write([]byte(reply))
	}))
	defer server.Close()
	client, err := New(Config{URL: server.URL, Token: token})
	if err != nil {
		t.Fatal(err)
	}
	page, err := client.ItemSellers(context.Background(), query)
	if err != nil || calls.Load() != 1 || len(page.Shops) != 1 || page.NextAfter != "other" {
		t.Fatal(page, calls.Load(), err)
	}
	shop := page.Shops[0]
	if shop.OfferID.String() != "other~p2" || shop.MinPrice.Kopecks() != 12345 || !shop.InStock {
		t.Fatal(shop)
	}
}
