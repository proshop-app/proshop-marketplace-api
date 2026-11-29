package http

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/testutil/catalogfixture"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const testAlternativesPath = "/api/v1/catalog/offers/"

type alternativeReads struct {
	ports.UnitOfWork
	database int
	search   int
}

func (r *alternativeReads) Do(ctx context.Context, fn func(context.Context, ports.Tx) error) error {
	r.database++
	return r.UnitOfWork.Do(ctx, fn)
}

func TestOfferAlternativesHTTP(t *testing.T) {
	handler, reads := alternativesHTTPHandler(t, taxonomy.Definition{
		Attributes: []taxonomy.Attribute{
			{Code: "size", Type: "string", DictionarySelection: true, Dictionary: "default_sizes"},
			{
				Code:       "finish",
				Type:       "enum",
				ValuesMeta: map[string]taxonomy.ValueMeta{"matte": {SecondaryLabel: "Матовый"}},
			},
		},
		Categories: []taxonomy.Category{{ID: "shirts", Schema: "clothes"}},
		Schemas:    map[string]taxonomy.Schema{"clothes": {Attributes: []string{"size", "finish"}}},
		DictionaryBindings: []taxonomy.DictionaryBinding{{
			CategoryID:    "shirts",
			AttributeCode: "size",
			Mode:          taxonomy.BindingReplace,
			Dictionaries:  []string{"sizes"},
		}},
		SelectionValues: map[string]taxonomy.DictionaryValues{
			"default_sizes": {ValuesMeta: map[string]taxonomy.ValueMeta{"50": {SecondaryLabel: "XL"}}},
			"sizes":         {ValuesMeta: map[string]taxonomy.ValueMeta{"50": {SecondaryLabel: "L"}}},
		},
	})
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
		`"image":"other/p2.jpg"`,
	} {
		if !strings.Contains(response.Body.String(), fragment) {
			t.Fatalf("нет %s: %s", fragment, response.Body.String())
		}
	}
	var result struct {
		Shops []struct {
			Offers []struct {
				Axes []map[string]any
			}
		}
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	want := []map[string]any{
		{"code": "size", "value": "50", "meta": map[string]any{"secondaryLabel": "L"}},
		{"code": "finish", "value": "matte", "meta": map[string]any{"secondaryLabel": "Матовый"}},
		{"code": "series", "value": "classic"},
	}
	if len(result.Shops) != 1 || len(result.Shops[0].Offers) != 1 ||
		!reflect.DeepEqual(result.Shops[0].Offers[0].Axes, want) {
		t.Fatalf("оси альтернативы: %s", response.Body.String())
	}
	if reads.search != 1 || reads.database != 0 {
		t.Fatalf("чтения за запрос: поиск %d, база %d", reads.search, reads.database)
	}
}

func TestOfferAlternativesHTTPValidation(t *testing.T) {
	handler, _ := alternativesHTTPHandler(t, taxonomy.Definition{})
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

func alternativesHTTPHandler(t *testing.T, definition taxonomy.Definition) (http.Handler, *alternativeReads) {
	t.Helper()
	index := fake.NewIndex()
	store := fake.NewStore()
	store.SeedTaxonomy(definition)
	reads := &alternativeReads{UnitOfWork: store}
	queries := catalogfixture.NewCatalogQueries(reads, nil, nil, nil, nil, nil)
	reads.database = 0
	itemID := "42"
	docs := []ports.OfferDocument{
		{ID: "own~hidden", TenantID: "own", ItemID: &itemID},
		{ID: "own~p1", TenantID: "own", ItemID: &itemID, Visible: true},
		{
			ID:                "other~p2",
			CategoryID:        "shirts",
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
				Axes: []catalog.VariantAxis{
					{Code: "size", Value: "50"},
					{Code: "finish", Value: "matte"},
					{Code: "series", Value: "classic"},
				},
			},
		},
	}
	if err := index.Put(context.Background(), docs); err != nil {
		t.Fatal(err)
	}
	selection := fake.AlternativeOffers(func(
		ctx context.Context, id ids.OfferID,
	) (ports.AlternativeSelection, error) {
		reads.search++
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
		Alternatives:           appcatalog.NewAlternativeQueries(selection, &queries.TaxonomyPresentation),
		Logger:                 slog.Default(),
		Registerer:             prometheus.NewRegistry(),
		RequestTimeout:         time.Second,
		ReferenceImportTimeout: time.Second,
	}), reads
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
