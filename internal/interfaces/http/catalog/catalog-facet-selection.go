package catalog

import (
	"context"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// Счётчики результата не раскрывают поисковый текст, значения фильтров или профили.
func rememberCatalogFacets(ctx context.Context, query ports.OfferQuery, facets []ports.Facet) {
	if !httpkit.HasRequestFacts(ctx) {
		return
	}
	selector, class := catalogFacetSelector(query.Facets)
	attributes := 0
	for _, facet := range facets {
		if strings.HasPrefix(facet.Code, "attr.") {
			attributes++
		}
	}
	httpkit.RememberCatalogFacets(ctx, httpkit.CatalogFacetFacts{
		Selector:   selector,
		Class:      class,
		Total:      len(facets),
		Attributes: attributes,
	})
}

func catalogFacetSelector(facets *[]ports.FacetCode) (string, string) {
	if facets == nil {
		return "all", "all"
	}
	if len(*facets) == 0 {
		return "none", "none"
	}
	codes := make([]string, 0, len(*facets))
	for _, code := range *facets {
		codes = append(codes, string(code))
	}
	class := "partial"
	if len(codes) == 5 {
		class = "all"
	}
	return strings.Join(codes, ","), class
}
