package searchapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/searchapi"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func TestOfferCardsBatchContract(t *testing.T) {
	type identity struct {
		TenantID  string `json:"tenantId"`
		ProductID string `json:"productId"`
	}
	want := []identity{
		{TenantID: "other", ProductID: "p2"},
		{TenantID: "other", ProductID: "missing"},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/internal/marketplace/offer-cards" {
			t.Errorf("запрос: %s %s", r.Method, r.URL.Path)
		}
		var query struct {
			Offers []identity `json:"offers"`
		}
		if err := json.NewDecoder(r.Body).Decode(&query); err != nil || !slices.Equal(query.Offers, want) {
			t.Errorf("пакет: %#v, ошибка: %v", query, err)
		}
		_, _ = w.Write([]byte(`{"items":[{"tenantId":"other","productId":"p2","itemId":"42","sellersCount":2,
			"visible":true,"price":12345}]}`))
	}))
	defer server.Close()
	client, err := searchapi.New(searchapi.Config{
		URL:   server.URL,
		Token: strings.Repeat("m", 32),
	})
	if err != nil {
		t.Fatal(err)
	}
	offers, err := client.GetMany(context.Background(), []ids.OfferID{
		{Tenant: "other", Product: "p2"},
		{Tenant: "other", Product: "missing"},
	})
	if err != nil || len(offers) != 1 {
		t.Fatalf("пакет: %+v, ошибка: %v", offers, err)
	}
	if item := offers[0]; item.ID != "other~p2" || item.ItemID == nil || *item.ItemID != "42" || item.Price != 12345 {
		t.Fatalf("документ: %+v", item)
	}
}
