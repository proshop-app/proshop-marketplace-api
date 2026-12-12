package catalog

import (
	"encoding/json"
	"testing"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	catalogview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/view"
)

func TestOfferAssetsOnlyInCard(t *testing.T) {
	for _, assets := range [][]string{nil, {"main", "detail"}} {
		card := ports.OfferDocument{Assets: assets}
		for _, detail := range []bool{true, false} {
			item := catalogview.Offer(card, &appcatalog.TaxonomyPresentation{})
			if detail {
				item = catalogview.OfferDetail(card, &appcatalog.TaxonomyPresentation{})
			}
			raw, err := json.Marshal(item)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			got, exists := fields["assets"]
			if exists != detail {
				t.Fatalf("карточка=%v: %s", detail, raw)
			}
			if detail {
				want := `[]`
				if len(assets) > 0 {
					want = `["main","detail"]`
				}
				if string(got) != want {
					t.Fatalf("assets=%s, ожидалось %s", got, want)
				}
			}
		}
	}
}
