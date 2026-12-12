package catalog

import (
	catalogview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/view"
)

// OfferPageJSON представляет страницу предложений и её фасеты.
type OfferPageJSON struct {
	FacetCategoryID    string                  `json:"facetCategoryId,omitempty"`
	AvailableFacetKeys []string                `json:"availableFacetKeys,omitempty"`
	Correction         *offerCorrectionJSON    `json:"correction,omitempty"`
	Receipt            string                  `json:"receipt,omitempty"`
	Facets             []facetJSON             `json:"facets"`
	Items              []catalogview.OfferJSON `json:"items"`
	Total              int                     `json:"total"`
	TotalRelation      string                  `json:"totalRelation"`
	Limited            bool                    `json:"limited"`
	Limit              int                     `json:"limit"`
	Offset             int                     `json:"offset"`
}

type offerCorrectionJSON struct {
	Query string `json:"query"`
	Kind  string `json:"kind"`
}

type recommendationsJSON struct {
	Items  []catalogview.OfferJSON `json:"items"`
	Reason string                  `json:"reason"`
}
