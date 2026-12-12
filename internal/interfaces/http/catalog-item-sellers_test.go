package http

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	httpbuyer "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/buyer"
	httpcatalog "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	httppromotion "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/promotion"
	httptaxonomy "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/testutil/catalogfixture"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

const testSellersPath = "/api/v1/catalog/items/42/sellers"

func TestItemSellersHTTP(t *testing.T) {
	index := fake.NewIndex()
	queries := catalogfixture.NewCatalogQueries(fake.NewStore(), index, nil, nil, nil, nil)
	handler := NewHandler(Deps{
		Buyer: httpbuyer.Dependencies{
			Presentation: queries,
		},
		Catalog: httpcatalog.Dependencies{
			Queries: queries,
		},
		Promotion: httppromotion.Dependencies{
			Presentation: queries,
		},
		Taxonomy: httptaxonomy.Dependencies{
			Catalog: queries,
		},
		Logger:     slog.Default(),
		Registerer: prometheus.NewRegistry(),
		Budget: httpkit.Budget{
			RequestTimeout:         time.Second,
			ReferenceImportTimeout: time.Second,
		},
	})
	calls := 0
	index.BeforeGet = func(context.Context, string) error {
		t.Fatal("загрузка карточки перед страницей продавцов")
		return nil
	}
	index.ReadItemSellers = func(_ context.Context, query ports.ItemSellersQuery) (ports.ItemSellersPage, error) {
		calls++
		if query.ItemID != "42" || query.ExcludeTenantID != "own" || query.Limit != 1 {
			t.Fatal(query)
		}
		if query.After == "other" {
			return ports.ItemSellersPage{}, nil
		}
		return ports.ItemSellersPage{
			Shops: []ports.ItemSeller{{
				OfferID:    ids.OfferID{Tenant: "other", Product: "p2"},
				SellerSlug: "other",
				SellerName: "Магазин",
				MinPrice:   money.FromKopecks(12345),
				InStock:    true,
			}},
			NextAfter: "other",
		}, nil
	}
	path := testSellersPath + "?excludeTenantId=own&limit=1"
	response := getItemSellers(handler, path, "RUB")
	expected := `{"shops":[{"tenantId":"other","offerId":"other~p2","seller":{"slug":"other","name":"Магазин"},` +
		`"minPrice":123.45,"inStock":true}],"nextAfter":"other"}`
	if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != expected || calls != 1 ||
		response.Header().Get(httpkit.MoneyUnitHeader) != "RUB" {
		t.Fatal(response.Code, response.Body.String(), calls)
	}
	response = getItemSellers(handler, path+"&after=other", "RUB")
	if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != `{"shops":[]}` || calls != 2 {
		t.Fatal(response.Code, response.Body.String(), calls)
	}
	checkItemSellersValidation(t, handler)
	if calls != 2 {
		t.Fatal("некорректный запрос дошёл до поиска", calls)
	}
}

func checkItemSellersValidation(t *testing.T, handler http.Handler) {
	t.Helper()
	for _, path := range []string{
		"/api/v1/catalog/items/0042/sellers",
		testSellersPath + "?limit=21",
		testSellersPath + "?limit=1&limit=2",
		testSellersPath + "?after=bad%20id",
		testSellersPath + "?excludeTenantId=",
	} {
		if response := getItemSellers(handler, path, "RUB"); response.Code != http.StatusBadRequest {
			t.Fatal(path, response.Code, response.Body.String())
		}
	}
	if response := getItemSellers(handler, testSellersPath, ""); response.Code != http.StatusConflict {
		t.Fatal(response.Code, response.Body.String())
	}
	old := "/api/v1/catalog/offers/own~p1/alternatives"
	if response := getItemSellers(handler, old, "RUB"); response.Code != http.StatusNotFound {
		t.Fatal(response.Code, response.Body.String())
	}
}

func getItemSellers(handler http.Handler, path, unit string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, path, nil)
	if unit != "" {
		request.Header.Set(httpkit.MoneyUnitHeader, unit)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
