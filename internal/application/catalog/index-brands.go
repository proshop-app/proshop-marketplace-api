package catalog

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
)

func brandKey(attributes map[string]json.RawMessage) string {
	if text := itemText(attributes, reference.BrandDictionary); text != nil {
		return reference.Key(*text)
	}
	return ""
}

func tileBrandKeys(tiles []ports.TileState) []string {
	keys := map[string]bool{}
	for _, tile := range tiles {
		for _, member := range tile.Members {
			if member.State.Product == nil {
				continue
			}
			attributes := member.State.Product.State().Card.Publication.Attributes
			if key := brandKey(attributes); key != "" {
				keys[key] = true
			}
		}
	}
	return slices.Collect(maps.Keys(keys))
}

func hideUnconfirmedBrand(doc *ports.OfferDocument, confirmed map[string]bool) {
	code := reference.BrandDictionary
	if _, present := doc.Attributes[code]; !present || confirmed[brandKey(doc.Attributes)] {
		return
	}
	// Открытая таксономия принимает исходный текст. В индекс идут только
	// написания, разрешённые действующим подтверждённым брендом.
	doc.Attributes = maps.Clone(doc.Attributes)
	doc.AttributeFacetValues = maps.Clone(doc.AttributeFacetValues)
	doc.AttributeSearchTerms = maps.Clone(doc.AttributeSearchTerms)
	delete(doc.Attributes, code)
	delete(doc.AttributeFacetValues, code)
	delete(doc.AttributeSearchTerms, code)
	// Сохранённый ранее ключ SKU мог содержать ID кандидата до проверки бренда.
	doc.VariantKey = ""
}
