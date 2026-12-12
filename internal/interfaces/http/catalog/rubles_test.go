package catalog

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

func TestPriceFacetConvertsOnlyMoney(t *testing.T) {
	price, number := json.Number("12345"), json.Number("12.345")
	result, err := facetResponses([]ports.Facet{
		{Code: "price", Min: &price, Buckets: []ports.PriceBucket{{From: 12345, To: 23456, Count: 7}}},
		{Code: "attr.width", Min: &number, Unit: "mm"},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(result)
	if err != nil || !strings.Contains(string(raw), `"min":123.45`) ||
		!strings.Contains(string(raw), `"min":12.345`) || !strings.Contains(string(raw), `"count":7`) {
		t.Fatalf("фасеты: %s, %v", raw, err)
	}
}
