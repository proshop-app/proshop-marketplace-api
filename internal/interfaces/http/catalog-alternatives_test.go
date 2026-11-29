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

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const testAlternativesPath = "/api/v1/catalog/offers/"

func TestOfferAlternativesHTTP(t *testing.T) {
	handler := alternativesHTTPHandler(t)
	path := testAlternativesPath + "own~p1/alternatives?deliveryCarrier=cdek&deliveryRegion=RU-MOW"
	response := getAlternativesHTTP(handler, path, "RUB")
	if response.Code != http.StatusOK || response.Header().Get(moneyUnitHeader) != "RUB" {
		t.Fatal(response.Code, response.Header(), response.Body.String())
	}
	for _, fragment := range []string{
		`"total":1`,
		`"truncated":false`,
		`"deliveryAvailable":true`,
		`"tenantId":"other"`,
		`"minPrice":123.45`,
		`"id":"other~p2"`,
		`"price":123.45`,
		`"basePrice":150`,
		`"available":2`,
		`"inStock":true`,
		`"checkoutAvailable":true`,
		`"axes":[{"code":"size","value":"M"}]`,
		`"image":"other/p2.jpg"`,
	} {
		if !strings.Contains(response.Body.String(), fragment) {
			t.Fatalf("нет %s: %s", fragment, response.Body.String())
		}
	}
}

func TestOfferAlternativesHTTPValidation(t *testing.T) {
	handler := alternativesHTTPHandler(t)
	for _, id := range []string{"missing~p1", "own~hidden"} {
		path := testAlternativesPath + id + "/alternatives"
		if response := getAlternativesHTTP(handler, path, "RUB"); response.Code != http.StatusNotFound {
			t.Fatal(response.Code, response.Body.String())
		}
	}
	path := testAlternativesPath + "own~p1/alternatives"
	if response := getAlternativesHTTP(handler, path, ""); response.Code != http.StatusConflict {
		t.Fatal(response.Code, response.Body.String())
	}
	response := getAlternativesHTTP(handler, path+"?deliveryCarrier=cdek", "RUB")
	if response.Code != http.StatusBadRequest {
		t.Fatal(response.Code, response.Body.String())
	}
}

func alternativesHTTPHandler(t *testing.T) http.Handler {
	t.Helper()
	itemID := "42"
	index := fake.NewIndex()
	docs := []ports.OfferDocument{
		{ID: "own~hidden", TenantID: "own", ItemID: &itemID},
		{ID: "own~p1", TenantID: "own", ItemID: &itemID, Visible: true},
		{
			ID:                "other~p2",
			ItemID:            &itemID,
			TenantID:          "other",
			SellerName:        "Другой магазин",
			SellerSlug:        "other",
			Image:             "other/p2.jpg",
			Price:             12345,
			BasePrice:         15000,
			Available:         2,
			InStock:           true,
			CheckoutAvailable: true,
			Visible:           true,
			Delivery: participant.DeliverySettings{
				Regions:  []string{"RU-MOW"},
				Carriers: []string{"cdek", "yandex"},
			},
			Variants: &catalog.Variants{
				Axes: []catalog.VariantAxis{{Code: "size", Value: "M"}},
			},
		},
	}
	if err := index.Put(context.Background(), docs); err != nil {
		t.Fatal(err)
	}
	selection := fake.AlternativeOffers(func(
		ctx context.Context, id ids.OfferID,
	) (ports.AlternativeSelection, error) {
		source, found, err := index.Get(ctx, id.String())
		if err != nil {
			return ports.AlternativeSelection{}, err
		}
		if !found || !source.Visible {
			return ports.AlternativeSelection{}, catalog.ErrOfferNotFound
		}
		return ports.AlternativeSelection{
			Offers: docs[2:],
			Total:  1,
		}, nil
	})
	return NewHandler(Deps{
		Alternatives:           appcatalog.NewAlternativeQueries(selection),
		Logger:                 slog.Default(),
		Registerer:             prometheus.NewRegistry(),
		RequestTimeout:         time.Second,
		ReferenceImportTimeout: time.Second,
	})
}

func getAlternativesHTTP(handler http.Handler, path, unit string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, path, nil)
	if unit != "" {
		request.Header.Set(moneyUnitHeader, unit)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
