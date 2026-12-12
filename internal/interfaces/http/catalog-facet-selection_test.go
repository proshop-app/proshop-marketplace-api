package http

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	"github.com/proshop-app/proshop-marketplace/internal/testutil/catalogfixture"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

type facetCountingIndex struct {
	ports.OfferIndex
	queries []ports.OfferQuery
}

func facetSelectionHandler(t *testing.T) catalogHandlers {
	t.Helper()
	store, index := fake.NewStore(), fake.NewIndex()
	store.SeedTaxonomy(taxonomy.Definition{
		Schemas: map[string]taxonomy.Schema{
			"s1": {Attributes: []string{"a1"}},
		},
		Categories: []taxonomy.Category{{ID: "c1", Schema: "s1"}},
		Attributes: []taxonomy.Attribute{
			{
				Code:  "a1",
				Name:  "Поле",
				Type:  "enum",
				Facet: true,
			},
		},
	})
	if err := index.Put(context.Background(), []ports.OfferDocument{
		{
			ID:         "t1~p1",
			URL:        "tovar",
			TenantID:   "t1",
			CategoryID: "c1",
			Visible:    true,
			Listed:     true,
			Version:    1,
			Attributes: map[string]json.RawMessage{
				"a1": json.RawMessage(`"v1"`),
			},
			Price:     money.FromKopecks(100).Kopecks(),
			BasePrice: money.FromKopecks(100).Kopecks(),
		},
	}); err != nil {
		t.Fatal(err)
	}
	return catalogHandlers{
		queries: catalogfixture.NewCatalogQueries(store, index, nil, nil, nil, fake.NewClock(time.Time{})),
	}
}

func TestCatalogFacetSelectionHTTP(t *testing.T) {
	h := facetSelectionHandler(t)
	for _, tc := range []struct {
		query    string
		codes    []string
		selector string
		class    string
		empty    bool
	}{
		{
			query:    "?limit=5",
			codes:    []string{"category", "tenant", "price", "inStock", "attr.a1"},
			selector: "all",
			class:    "all",
		},
		{
			query:    "?limit=100",
			codes:    []string{"category", "tenant", "price", "inStock", "attr.a1"},
			selector: "all",
			class:    "all",
		},
		{
			query:    "?facets=category&q=missing",
			codes:    []string{"category"},
			selector: "category",
			class:    "partial",
			empty:    true,
		},
		{
			query:    "?facets=none",
			codes:    []string{},
			selector: "none",
			class:    "none",
		},
		{
			query:    "?facets=category&facets=tenant,attributes",
			codes:    []string{"category", "tenant", "attr.a1"},
			selector: "category,tenant,attributes",
			class:    "partial",
		},
		{
			query:    "?facets=attributes",
			codes:    []string{"attr.a1"},
			selector: "attributes",
			class:    "partial",
		},
		{
			query:    "?facets=category&attributeFacets=true",
			codes:    []string{"category", "attr.a1"},
			selector: "category,attributes",
			class:    "partial",
		},
		{
			query:    "?facets=category,tenant,inStock,price,attributes",
			codes:    []string{"category", "tenant", "price", "inStock", "attr.a1"},
			selector: "category,tenant,inStock,price,attributes",
			class:    "all",
		},
		{
			query:    "?facets=&attributeFacets=false",
			codes:    []string{},
			selector: "none",
			class:    "none",
		},
		{
			query:    "?facets=",
			codes:    []string{"attr.a1"},
			selector: "attributes",
			class:    "partial",
		},
		{
			query:    "?attributeFacets=false",
			codes:    []string{"category", "tenant", "price", "inStock"},
			selector: "category,tenant,inStock,price",
			class:    "partial",
		},
		{
			query:    "?attributeFacets=true",
			codes:    []string{"category", "tenant", "price", "inStock", "attr.a1"},
			selector: "all",
			class:    "all",
		},
		{
			query:    "?facets=category,tenant&attributeFacets=false",
			codes:    []string{"category", "tenant"},
			selector: "category,tenant",
			class:    "partial",
		},
		{
			query:    "?facets=category",
			codes:    []string{"category"},
			selector: "category",
			class:    "partial",
		},
	} {
		t.Run(tc.query, func(t *testing.T) {
			var logs bytes.Buffer
			registry := prometheus.NewRegistry()
			handler := httpkit.Observe(
				slog.New(slog.NewJSONHandler(&logs, nil)),
				httpkit.NewMetrics(registry),
				http.HandlerFunc(h.list),
			)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/offers"+tc.query, nil))
			if response.Code != http.StatusOK {
				t.Fatal(response.Code, response.Body.String())
			}
			var page offerPageJSON
			if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
				t.Fatal(err)
			}
			codes := []string{}
			for _, facet := range page.Facets {
				codes = append(codes, facet.Code)
			}
			wantTotal := 1
			if tc.empty {
				wantTotal = 0
			}
			if !reflect.DeepEqual(codes, tc.codes) || page.Total != wantTotal || len(page.Items) != wantTotal {
				t.Fatalf("неверная выдача/выбор фасетов: %s", response.Body.String())
			}
			var record struct {
				Selector   string `json:"catalogFacetSelector"`
				Total      *int   `json:"catalogFacetCount"`
				Attributes *int   `json:"catalogAttributeFacetCount"`
			}
			if err := json.Unmarshal(logs.Bytes(), &record); err != nil {
				t.Fatal(err)
			}
			if record.Selector != tc.selector {
				t.Fatalf("неверный селектор в журнале: %s", logs.String())
			}
			assertCatalogOfferCounters(t, registry, tc.class)
			attributes := 0
			for _, code := range codes {
				if strings.HasPrefix(code, "attr.") {
					attributes++
				}
			}
			if record.Total == nil || record.Attributes == nil ||
				*record.Total != len(codes) || *record.Attributes != attributes {
				t.Fatalf("журнал не отражает фактические фасеты ответа: %s", logs.String())
			}
		})
	}
	for _, query := range []string{
		"?facets=missing",
		"?facets=category,category",
		"?facets=category,",
		"?facets=category&facets=category",
		"?facets=category,none",
		"?facets=none&facets=tenant",
		"?facets=none&attributeFacets=true",
		"?facets=attributes&attributeFacets=false",
		"?facets=attributes,attributes",
		"?facets=&facets=category",
		"?facets=category,%20tenant",
		"?attributeFacets=1",
		"?attributeFacets=FALSE",
		"?attributeFacets=",
		"?attributeFacets=false&attributeFacets=true",
	} {
		response := httptest.NewRecorder()
		var logs bytes.Buffer
		registry := prometheus.NewRegistry()
		handler := httpkit.Observe(
			slog.New(slog.NewJSONHandler(&logs, nil)),
			httpkit.NewMetrics(registry),
			http.HandlerFunc(h.list),
		)
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/offers"+query, nil))
		assertCatalogOfferCounters(t, registry, "")
		if response.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d, %s", query, response.Code, response.Body.String())
		}
	}
}

func assertCatalogOfferCounters(t *testing.T, registry *prometheus.Registry, selected string) {
	t.Helper()
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, family := range families {
		if family.GetName() != "marketplace_catalog_offers_total" {
			continue
		}
		for _, metric := range family.Metric {
			want := float64(0)
			if metric.Label[0].GetValue() == selected {
				want = 1
			}
			if metric.GetCounter().GetValue() != want {
				t.Fatalf("неверный счётчик %s: %v", metric.Label[0].GetValue(), metric.GetCounter().GetValue())
			}
			found++
		}
	}
	if found != 3 {
		t.Fatalf("ожидались только три класса селектора, получено %d", found)
	}
}

func TestCatalogFacetResponseBytesAfterRublesMigration(t *testing.T) {
	// Историческая фикстура сохранена; актуальная использует рубли и не содержит удалённого порога доставки.
	want, err := os.ReadFile("testdata/catalog-offers-rubles.json")
	if err != nil {
		t.Fatal(err)
	}
	h := facetSelectionHandler(t)
	response := httptest.NewRecorder()
	h.list(response, httptest.NewRequest(http.MethodGet, "/offers?limit=5", nil))
	if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), want) {
		t.Fatalf("ответ без селектора изменился: %s", response.Body.String())
	}
}

func catalogPanelFixture(t *testing.T) (catalogHandlers, *facetCountingIndex) {
	ctx := context.Background()
	store, index := fake.NewStore(), fake.NewIndex()
	store.SeedTaxonomy(taxonomy.Definition{
		Attributes: []taxonomy.Attribute{
			{Code: "a1", Type: "string", Facet: true},
			{Code: "a2", Type: "string"},
			{Code: "a3", Type: "string", Facet: true},
		},
		Schemas: map[string]taxonomy.Schema{
			"s1": {
				Attributes:     []string{"a1", "a2", "a3"},
				FacetOverrides: map[string]taxonomy.FacetOverride{"a2": taxonomy.FacetOn},
				FacetLayout: &taxonomy.FacetLayout{
					Primary:    []string{"a2"},
					Additional: []string{"a3", "a1"},
				},
			},
		},
		Categories: []taxonomy.Category{
			{
				ID: "c1",
				FacetLayout: &taxonomy.FacetLayout{
					Primary: []string{
						taxonomy.FilterPrice,
						"a2",
						taxonomy.FilterInStock,
						taxonomy.FilterSeller,
						taxonomy.FilterCategory,
					},
					Additional: []string{},
				},
				Children: []taxonomy.Category{{ID: "c2", Schema: "s1"}},
			},
		},
	})
	if err := index.Put(ctx, []ports.OfferDocument{{
		ID:           "t1~p1",
		TenantID:     "t1",
		CategoryID:   "c2",
		CategoryPath: []string{"c1", "c2"},
		Listed:       true,
		Visible:      true,
		Version:      1,
		Attributes: map[string]json.RawMessage{
			"a1": json.RawMessage(`"v1"`),
			"a2": json.RawMessage(`"v2"`),
		},
	}}); err != nil {
		t.Fatal(err)
	}
	search := &facetCountingIndex{OfferIndex: index}
	handler := catalogHandlers{
		queries: catalogfixture.NewCatalogQueries(store, search, nil, nil, nil, fake.NewClock(time.Time{})),
	}
	return handler, search
}

func TestCatalogPanelOrderHTTP(t *testing.T) {
	for _, tc := range []struct {
		query   string
		codes   []string
		primary []bool
		fields  []string
	}{
		{
			query:   "category=c2&facets=attributes",
			codes:   []string{"attr.a2", "attr.a1"},
			primary: []bool{true, false},
			fields:  []string{"a2", "a3", "a1"},
		},
		{
			query:   "category=c1",
			codes:   []string{"price", "attr.a2", "inStock", "tenant", "category"},
			primary: []bool{true, true, true, true, true},
			fields:  []string{"a2"},
		},
	} {
		t.Run(tc.query, func(t *testing.T) {
			handler, search := catalogPanelFixture(t)
			response := httptest.NewRecorder()
			handler.list(response, httptest.NewRequest(http.MethodGet, "/offers?"+tc.query, nil))
			var page offerPageJSON
			if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &page) != nil {
				t.Fatal(response.Code, response.Body.String())
			}
			if len(search.queries) != 1 {
				t.Fatalf("поисковых запросов: %d", len(search.queries))
			}
			var codes, fields []string
			var primary []bool
			for _, facet := range page.Facets {
				codes = append(codes, facet.Code)
				primary = append(primary, facet.Primary)
			}
			for _, field := range search.queries[0].FacetFields {
				fields = append(fields, field.Code)
			}
			if !reflect.DeepEqual(codes, tc.codes) || !reflect.DeepEqual(primary, tc.primary) ||
				!reflect.DeepEqual(fields, tc.fields) {
				t.Fatalf("ответ %v, основные %v, запрос %v", codes, primary, fields)
			}
		})
	}
}

func (index *facetCountingIndex) Search(ctx context.Context, query ports.OfferQuery) (ports.OfferPage, error) {
	index.queries = append(index.queries, query)
	return index.OfferIndex.Search(ctx, query)
}
