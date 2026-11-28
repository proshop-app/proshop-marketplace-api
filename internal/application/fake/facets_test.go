package fake

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

func TestFacetCountsDocumentsAndKeepsExactPriceBounds(t *testing.T) {
	candidates := []ports.OfferDocument{
		{
			Price:                9007199254740993,
			Listed:               true,
			AttributeFacetValues: map[string][]string{"a1": {"v2", "v1"}},
		},
		{
			Price:                9007199254740992,
			Listed:               true,
			AttributeFacetValues: map[string][]string{"a1": {}},
			Attributes:           map[string]json.RawMessage{"a1": json.RawMessage(`"v3"`)},
		},
		{
			Price:      9007199254740994,
			Listed:     true,
			Attributes: map[string]json.RawMessage{"a1": json.RawMessage(`"v1"`)},
		},
	}
	query := ports.OfferQuery{
		Facets:      &[]ports.FacetCode{ports.FacetPrice, ports.FacetAttributes},
		FacetFields: []taxonomy.Attribute{{Code: "a1", Type: "enum"}},
	}

	facets := fakeFacets(candidates, query)
	if len(facets) != 2 || facets[0].Code != "price" || facets[1].Code != "attr.a1" {
		t.Fatalf("ожидались цена и атрибут в этом порядке: %+v", facets)
	}
	price, attribute := facets[0], facets[1]
	if price.Count != 3 || price.Min == nil || price.Max == nil ||
		price.Min.String() != "9007199254740992" || price.Max.String() != "9007199254740994" {
		t.Fatalf("границы цен в копейках: %+v", price)
	}
	want := []ports.FacetBucket{{Value: "v1", Count: 2}, {Value: "v2", Count: 1}}
	if attribute.Count != 3 || !slices.Equal(attribute.Values, want) {
		t.Fatalf("число документов и корзины атрибута: %+v", attribute)
	}
}
