package catalog

import (
	"net/url"
	"strings"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const maxOfferIDs = 20

func parseOfferIDs(values url.Values) ([]ids.OfferID, error) {
	for key := range values {
		switch key {
		case "q", "tenant", "groupId", "itemId", "category", "priceMin", "priceMax", "inStock":
			return nil, appcatalog.ErrInvalidQuery
		case "sort", "limit", "offset", "track", "facetKeys", "priceHistogram":
			return nil, appcatalog.ErrInvalidQuery
		}
		if strings.HasPrefix(key, "attr.") {
			return nil, appcatalog.ErrInvalidQuery
		}
	}
	if len(values["ids"]) == 0 || len(values["ids"]) > maxOfferIDs {
		return nil, appcatalog.ErrInvalidQuery
	}
	offerIDs := make([]ids.OfferID, 0, len(values["ids"]))
	seen := make(map[ids.OfferID]bool)
	for _, raw := range values["ids"] {
		id, err := ids.ParseOfferID(raw)
		if err != nil {
			return nil, appcatalog.ErrInvalidQuery
		}
		if !seen[id] {
			offerIDs = append(offerIDs, id)
			seen[id] = true
		}
	}
	return offerIDs, nil
}
