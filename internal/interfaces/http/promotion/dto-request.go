package promotion

import (
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type promotionOperatorInput struct {
	Title         string                `json:"title"`
	TenantID      ids.TenantID          `json:"tenantId"`
	Kind          promotion.Kind        `json:"kind"`
	PlacementCode string                `json:"placementCode"`
	Position      int                   `json:"position"`
	Target        promotionTargetJSON   `json:"target"`
	Period        promotion.Period      `json:"period"`
	Marking       promotionMarkingInput `json:"marking"`
}

type promotionTenantInput struct {
	Title         string                `json:"title"`
	PlacementCode string                `json:"placementCode"`
	Position      int                   `json:"position"`
	OfferID       string                `json:"offerId"`
	From          string                `json:"from"`
	Weeks         int                   `json:"weeks"`
	Marking       promotionMarkingInput `json:"marking"`
}
