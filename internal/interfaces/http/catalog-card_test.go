package http

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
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
)

func TestOfferCardItemID(t *testing.T) {
	index := fake.NewIndex()
	itemID, sellersCount := "9223372036854775807", 2
	items := []ports.OfferDocument{
		{
			ID:           "t1~p1",
			TenantID:     "t1",
			ProductID:    "p1",
			Visible:      true,
			ItemID:       &itemID,
			SellersCount: &sellersCount,
		},
		{
			ID:        "t1~p2",
			TenantID:  "t1",
			ProductID: "p2",
			Visible:   true,
		},
	}
	if err := index.Put(context.Background(), items); err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(Deps{
		Buyer: httpbuyer.Dependencies{
			Presentation: catalogfixture.NewCatalogQueries(fake.NewStore(), index, nil, nil, nil, nil),
		},
		Catalog: httpcatalog.Dependencies{
			Queries: catalogfixture.NewCatalogQueries(fake.NewStore(), index, nil, nil, nil, nil),
		},
		Promotion: httppromotion.Dependencies{
			Presentation: catalogfixture.NewCatalogQueries(fake.NewStore(), index, nil, nil, nil, nil),
		},
		Taxonomy: httptaxonomy.Dependencies{
			Catalog: catalogfixture.NewCatalogQueries(fake.NewStore(), index, nil, nil, nil, nil),
		},
		Logger:     slog.Default(),
		Registerer: prometheus.NewRegistry(),
		Budget: httpkit.Budget{
			RequestTimeout:         time.Second,
			ReferenceImportTimeout: time.Second,
		},
	})
	for _, item := range items {
		t.Run(item.ID, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/v1/catalog/offers/"+item.ID, nil)
			request.Header.Set(httpkit.MoneyUnitHeader, "RUB")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			var body map[string]json.RawMessage
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || response.Code != http.StatusOK {
				t.Fatal(response.Code, response.Body.String(), err)
			}
			if item.ItemID == nil {
				if _, exists := body["itemId"]; exists {
					t.Fatal(response.Body.String())
				}
				return
			}
			if string(body["itemId"]) != strconv.Quote(itemID) || string(body["sellersCount"]) != "2" {
				t.Fatal(response.Body.String())
			}
		})
	}
}
