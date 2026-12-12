package promotion

import (
	catalogview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/view"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type sponsoredJSON struct {
	Position    int                   `json:"position"`
	PromotionID ids.UUID              `json:"promotionId"`
	ERID        string                `json:"erid"`
	Offer       catalogview.OfferJSON `json:"offer"`
}
