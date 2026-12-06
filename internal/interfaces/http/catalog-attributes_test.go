package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/testutil/catalogfixture"
)

func TestPublicOfferAttributes(t *testing.T) {
	store, index := fake.NewStore(), fake.NewIndex()
	store.SeedTaxonomy(taxonomy.Definition{
		Categories: []taxonomy.Category{{ID: "leaf", Schema: "schema"}},
		Schemas:    map[string]taxonomy.Schema{"schema": {Attributes: []string{"b", "a", "missing", "c"}}},
		Attributes: []taxonomy.Attribute{
			{Code: "a", Name: "Число", Type: "number"},
			{Code: "b", Name: "Признак", Type: "boolean"},
			{Code: "missing", Name: "Не заполнено", Type: "string"},
			{
				Code:        "c",
				Name:        "Цвет изделия",
				DisplayName: "Цвет",
				Type:        "enum",
				ValuesMeta:  map[string]taxonomy.ValueMeta{"Зелёный": {Hex: "#388E3C"}},
			},
		},
	})
	doc := ports.OfferDocument{
		ID:           "t1~p1",
		TenantID:     "t1",
		ProductID:    "p1",
		CategoryID:   "leaf",
		CategoryPath: []string{"leaf"},
		Visible:      true,
		Listed:       true,
		Attributes: map[string]json.RawMessage{
			"a":       json.RawMessage("0"),
			"b":       json.RawMessage("false"),
			"c":       json.RawMessage(`"Зелёный"`),
			"removed": json.RawMessage(`"Вне схемы"`),
		},
	}
	if err := index.Put(context.Background(), []ports.OfferDocument{doc}); err != nil {
		t.Fatal(err)
	}
	h := catalogHandlers{queries: catalogfixture.NewCatalogQueries(store, index, nil, nil, nil, nil)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /offers", h.list)
	mux.HandleFunc("GET /offers/{offerId}", h.card)
	want := []map[string]any{
		{"code": "b", "name": "Признак", "value": false},
		{"code": "a", "name": "Число", "value": 0.0},
		{"code": "c", "name": "Цвет", "value": "Зелёный", "meta": map[string]any{"hex": "#388E3C"}},
	}
	for _, path := range []string{"/offers/t1~p1", "/offers?ids=t1~p1", "/offers?category=leaf"} {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK {
			t.Fatal(path, response.Code, response.Body.String())
		}
		var offer map[string]json.RawMessage
		if err := json.Unmarshal(response.Body.Bytes(), &offer); err != nil {
			t.Fatal(err)
		}
		if items, exists := offer["items"]; exists {
			var rows []map[string]json.RawMessage
			if err := json.Unmarshal(items, &rows); err != nil || len(rows) != 1 {
				t.Fatal(path, string(items), err)
			}
			offer = rows[0]
		}
		var attrs []map[string]any
		if err := json.Unmarshal(offer["attributes"], &attrs); err != nil || !reflect.DeepEqual(attrs, want) {
			t.Fatal(path, string(offer["attributes"]), err)
		}
		if _, exists := offer["attributeDetails"]; exists {
			t.Fatal(path, "обнаружено удалённое поле")
		}
	}
}
