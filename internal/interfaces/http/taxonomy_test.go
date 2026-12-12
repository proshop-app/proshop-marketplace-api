package http

import (
	"context"
	"encoding/json"
	"io"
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
	apptaxonomy "github.com/proshop-app/proshop-marketplace/internal/application/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	httpbuyer "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/buyer"
	httpcatalog "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog"
	catalogquery "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/query"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	httpoperator "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/operator"
	httppromotion "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/promotion"
	httptaxonomy "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/testutil/catalogfixture"
	pricemoney "github.com/proshop-app/proshop-marketplace/pkg/money"
)

const testTaxonomyYAML = `- id: c1
  name: Категория
  title: Полное имя категории
  slug: c1
  schema: s1
`

type taxonomyHTTPFixture struct {
	store *fake.Store
	index *fake.Index
	clock *fake.Clock
	call  func(method, path, body, token, etag string) *httptest.ResponseRecorder
}

func newTaxonomyHTTPFixture(t *testing.T) taxonomyHTTPFixture {
	store := fake.NewStore()
	store.SeedTaxonomy(taxonomy.Definition{
		Version: 1,
		Attributes: []taxonomy.Attribute{
			{
				Code:       "a1",
				Name:       "Атрибут",
				Type:       "enum",
				Dictionary: "a1",
				Values:     []string{"v1", "v2"},
				Facet:      true,
			},
		},
		Schemas: map[string]taxonomy.Schema{
			"s1": {
				Attributes: []string{"a1"},
				Identity:   &taxonomy.SchemaIdentity{Model: []string{"a1"}, Axes: []string{}},
			},
		},
		Categories: []taxonomy.Category{
			{
				ID:     "c1",
				Name:   "Категория",
				Title:  "Полное имя категории",
				Slug:   "c1",
				Schema: "s1",
			},
		},
	})
	seedHTTPDictionary(t, store)
	clock := fake.NewClock(time.Now())
	index := fake.NewIndex()
	handler := NewHandler(Deps{
		Budget: httpkit.Budget{
			RequestTimeout:         time.Minute,
			ReferenceImportTimeout: time.Minute,
		},
		Registerer: prometheus.NewRegistry(),
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Taxonomy: httptaxonomy.Dependencies{
			Service: apptaxonomy.NewService(store, clock, nil),
			Catalog: catalogfixture.NewCatalogQueries(
				store,
				index,
				fake.NewPlatform(),
				nil,
				nil,
				fake.NewClock(time.Time{}),
			),
		},
		Buyer: httpbuyer.Dependencies{
			Presentation: catalogfixture.NewCatalogQueries(
				store,
				index,
				fake.NewPlatform(),
				nil,
				nil,
				fake.NewClock(time.Time{}),
			),
		},
		Catalog: httpcatalog.Dependencies{
			Queries: catalogfixture.NewCatalogQueries(
				store,
				index,
				fake.NewPlatform(),
				nil,
				nil,
				fake.NewClock(time.Time{}),
			),
		},
		Promotion: httppromotion.Dependencies{
			Presentation: catalogfixture.NewCatalogQueries(
				store,
				index,
				fake.NewPlatform(),
				nil,
				nil,
				fake.NewClock(time.Time{}),
			),
		},
		Operator: httpoperator.Dependencies{
			Token: "token",
		},
	})
	call := func(method, path, body, token, etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("X-Marketplace-Money-Unit", "RUB")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if etag != "" {
			if method == http.MethodPut {
				r.Header.Set("If-Match", etag)
			} else {
				r.Header.Set("If-None-Match", etag)
			}
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	return taxonomyHTTPFixture{store: store, index: index, clock: clock, call: call}
}

func TestTaxonomyHTTP(t *testing.T) {
	call := newTaxonomyHTTPFixture(t).call
	if w := call(http.MethodPut, "/api/v1/operator/taxonomy/categories", testTaxonomyYAML, "", ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	for _, path := range []string{
		"/api/v1/taxonomy/categories",
		"/api/v1/taxonomy/categories/c1/schema",
		"/api/v1/taxonomy/version",
		"/api/v1/taxonomy/attributes",
		"/api/v1/taxonomy/schemas",
	} {
		w := call(http.MethodGet, path, "", "", "")
		if w.Code != 200 || w.Header().Get("ETag") != `"taxonomy-1"` || w.Header().Get("X-Taxonomy-Version") != "1" {
			t.Fatal(w.Code, w.Header(), w.Body.String())
		}
		if strings.Contains(path, "/categories") &&
			(!strings.Contains(w.Body.String(), `"slug":"c1"`) ||
				!strings.Contains(w.Body.String(), `"title":"Полное имя категории"`)) {
			t.Fatalf("нет адреса или полного имени в API: %s", w.Body.String())
		}
		if strings.HasSuffix(path, "/schema") || strings.HasSuffix(path, "/schemas") {
			if !strings.Contains(w.Body.String(), `"identity":{"model":["a1"],"axes":[]}`) {
				t.Fatalf("нет identity в API: %s", w.Body.String())
			}
		}
		w = call(http.MethodGet, path, "", "", `"other", W/"taxonomy-1"`)
		if w.Code != 304 || w.Body.Len() != 0 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if w := call(http.MethodGet, "/api/v1/taxonomy/categories/missing/schema", "", "", ""); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := call(http.MethodGet, "/api/v1/operator/taxonomy", "", "", ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := call(http.MethodGet, "/api/v1/operator/taxonomy", "", "token", ""); w.Code != 200 {
		t.Fatal(w.Code)
	}
	for _, part := range []string{"categories", "attributes", "schemas"} {
		path := "/api/v1/operator/taxonomy/" + part
		w := call(http.MethodGet, path, "", "token", "")
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		etag := w.Header().Get("ETag")
		downloaded := w.Body.String()
		w = call(http.MethodPut, path, downloaded, "token", etag)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		if stale := call(http.MethodPut, path, downloaded, "token", etag); stale.Code != 409 {
			t.Fatal(stale.Code, stale.Body.String())
		}
	}
	w := call(http.MethodPut, "/api/v1/operator/taxonomy/categories", testTaxonomyYAML, "token", "")
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
	w = call(
		http.MethodPut,
		"/api/v1/operator/taxonomy/categories",
		testTaxonomyYAML+"  unknown: true\n",
		"token",
		`"taxonomy-4"`,
	)
	if w.Code != 400 {
		t.Fatal(w.Code, w.Body.String())
	}
	if old := call(http.MethodPut, "/api/v1/operator/taxonomy", testTaxonomyYAML, "token", ""); old.Code != 404 {
		t.Fatal(old.Code)
	}
}

func TestTaxonomyCatalogHTTP(t *testing.T) {
	f := newTaxonomyHTTPFixture(t)
	store, index, clock, call := f.store, f.index, f.clock, f.call
	projector := appcatalog.NewProjector(store, clock, nil, "https://bucket.example")
	if err := projector.ApplyProduct(context.Background(), appcatalog.ProductEvent{
		Snapshot: catalog.Snapshot{
			TenantID:  "t1",
			ProductID: "p1",
			Revision:  1,
			At:        clock.Now(),
			Card:      catalog.Card{Name: "Товар"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	w := call(http.MethodGet, "/api/v1/operator/catalog/offers/t1~p1/publication", "", "token", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "taxonomy.card_missing") {
		t.Fatal(w.Code, w.Body.String())
	}
	w = call(http.MethodGet, "/api/v1/operator/catalog/offers/t1~p1/publication", "", "", "")
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	if err := index.Put(context.Background(), []ports.OfferDocument{
		{
			ID:           "t1~p1",
			TenantID:     "t1",
			ProductID:    "p1",
			CategoryID:   "c1",
			CategoryPath: []string{"c1"},
			Attributes:   map[string]json.RawMessage{"a1": json.RawMessage(`"v1"`)},
			Listed:       true,
			Visible:      true,
			Version:      1,
			Price:        pricemoney.FromKopecks(0).Kopecks(),
			BasePrice:    pricemoney.FromKopecks(0).Kopecks(),
		},
	}); err != nil {
		t.Fatal(err)
	}
	w = call(http.MethodGet, "/api/v1/catalog/offers?category=c1&attr.a1=v1", "", "", "")
	var page httpcatalog.OfferPageJSON
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || page.Total != 1 || len(page.Facets) != 5 || len(page.Items[0].Attributes) != 1 ||
		page.Items[0].Attributes[0].Code != "a1" || string(page.Items[0].Attributes[0].Value) != `"v1"` {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if w := call(http.MethodGet, "/api/v1/catalog/offers?tenant=t1&tenant=t2&groupId=g1", "", "", ""); w.Code != 400 {
		t.Fatal(w.Code)
	}

	for _, raw := range []string{"", "false", "0", "bad"} {
		w := call(http.MethodGet, "/api/v1/catalog/offers?track="+raw, "", "", "")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("track=%s: %d %s", raw, w.Code, w.Body.String())
		}
	}

	if w := call(http.MethodGet, "/api/v1/catalog/offers?attr.a1=v3", "", "", ""); w.Code != 400 {
		t.Fatal(w.Code)
	}
}

func TestAttributeQueryParsing(t *testing.T) {
	r := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/catalog/offers?tenant=t1&tenant=t2&attr.a1=v1&attr.a1=v2&attr.a2.min=1.5&attr.a2.max=3",
		nil,
	)
	r.Header.Set("X-Marketplace-Money-Unit", "RUB")
	q, err := catalogquery.ParseOfferQuery(r)
	if len(q.TenantIDs) != 2 || q.TenantIDs[0] != "t1" || q.TenantIDs[1] != "t2" {
		t.Fatal(q.TenantIDs)
	}
	if err != nil || len(q.Attributes["a1"].Values) != 2 || q.Attributes["a2"].Min != "1.5" {
		t.Fatalf("%+v %v", q, err)
	}
}

func seedHTTPDictionary(t *testing.T, store *fake.Store) {
	t.Helper()
	state := reference.DictionaryState{
		Code:   "a1",
		Kind:   reference.KindClosed,
		Limits: reference.DefaultLimits(),
	}
	store.SeedReferenceDictionary(state)
	err := store.Do(context.Background(), func(ctx context.Context, tx ports.Tx) error {
		entries := []*reference.Entry{}
		generator := &fake.IDs{}
		for _, value := range []string{"v1", "v2"} {
			entry, err := reference.NewEntry(
				reference.RestoreDictionary(state),
				reference.NewEntryInput{
					ID:               generator.NewUUID(),
					CanonicalAliasID: generator.NewUUID(),
					Name:             value,
					Status:           reference.StatusConfirmed,
					Source:           reference.SourceSeed,
				},
				time.Now(),
			)
			if err != nil {
				return err
			}
			entry.Bump(time.Now())
			entries = append(entries, entry)
		}
		return tx.Reference().Save(ctx, entries, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTrackQueryParsing(t *testing.T) {
	for _, suffix := range []string{"", "&track=true", "&track=1"} {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/catalog/offers?q=test"+suffix, nil)
		r.Header.Set("X-Marketplace-Money-Unit", "RUB")
		query, err := catalogquery.ParseOfferQuery(r)
		if err != nil || query.TrackQuery != (suffix != "") {
			t.Fatalf("%s: %+v %v", suffix, query, err)
		}
	}
	for _, raw := range []string{"", "false", "0", "TRUE", "yes", "true&track=1"} {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/catalog/offers?track="+raw, nil)
		r.Header.Set("X-Marketplace-Money-Unit", "RUB")
		if _, err := catalogquery.ParseOfferQuery(r); err == nil {
			t.Fatalf("принят track=%s", raw)
		}
	}
}

func TestTaxonomyAttributeFormatHTTP(t *testing.T) {
	store := fake.NewStore()
	store.SeedTaxonomy(taxonomy.Definition{
		Version:    1,
		Attributes: []taxonomy.Attribute{{Code: "identifier", Name: "Идентификатор", Type: "string", Format: "isbn"}},
		Schemas:    map[string]taxonomy.Schema{"s1": {Attributes: []string{"identifier"}}},
		Categories: []taxonomy.Category{{ID: "c1", Name: "Категория", Slug: "c1", Schema: "s1"}},
	})
	handler := NewHandler(Deps{
		Budget: httpkit.Budget{
			RequestTimeout:         time.Minute,
			ReferenceImportTimeout: time.Minute,
		},
		Registerer: prometheus.NewRegistry(),
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Taxonomy: httptaxonomy.Dependencies{
			Service: apptaxonomy.NewService(store, fake.NewClock(time.Now()), nil),
		},
	})
	for _, path := range []string{"/api/v1/taxonomy/attributes", "/api/v1/taxonomy/categories/c1/schema"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		var body struct {
			Attributes []taxonomy.Attribute `json:"attributes"`
		}
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &body) != nil ||
			len(body.Attributes) != 1 || body.Attributes[0].Format != "isbn" {
			t.Fatal(path, response.Code, response.Body.String())
		}
	}
}

func TestTaxonomyFacetSnapshotHTTP(t *testing.T) {
	store := fake.NewStore()
	store.SeedTaxonomy(taxonomy.Definition{
		Version: 1,
		Attributes: []taxonomy.Attribute{
			{
				Code:         "color",
				Name:         "Цвет",
				Type:         "enum",
				Values:       []string{"Зелёный", "Хаки"},
				FacetOptions: []string{"Зелёный"},
				FacetValuesByValue: map[string][]string{
					"Зелёный": {"Зелёный"},
					"Хаки":    {"Зелёный"},
				},
				ValuesMeta: map[string]taxonomy.ValueMeta{"Зелёный": {Hex: "#008000"}},
			},
		},
	})
	handler := NewHandler(Deps{
		Budget: httpkit.Budget{
			RequestTimeout:         time.Minute,
			ReferenceImportTimeout: time.Minute,
		},
		Registerer: prometheus.NewRegistry(),
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Taxonomy: httptaxonomy.Dependencies{
			Service: apptaxonomy.NewService(store, fake.NewClock(time.Now()), nil),
		},
	})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/taxonomy/attributes", nil))
	var body struct {
		Attributes []struct {
			FacetOptions       []string                      `json:"facetOptions"`
			FacetValuesByValue map[string][]string           `json:"facetValuesByValue"`
			ValuesMeta         map[string]taxonomy.ValueMeta `json:"valuesMeta"`
		} `json:"attributes"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &body) != nil ||
		len(body.Attributes) != 1 {
		t.Fatal(response.Code, response.Body.String())
	}
	attribute := body.Attributes[0]
	if !reflect.DeepEqual(attribute.FacetOptions, []string{"Зелёный"}) ||
		!reflect.DeepEqual(attribute.FacetValuesByValue["Хаки"], []string{"Зелёный"}) ||
		attribute.ValuesMeta["Зелёный"].Hex != "#008000" {
		t.Fatal(response.Body.String())
	}
}
