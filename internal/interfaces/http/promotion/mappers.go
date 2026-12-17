package promotion

import (
	apppromotion "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
)

func placementResponse(p promotion.PlacementState) promotionPlacementJSON {
	prices := map[int]int64{}
	for position, value := range p.PositionPrices {
		prices[position] = value.Kopecks()
	}
	return promotionPlacementJSON{
		Code:                p.Code,
		Surface:             p.Surface,
		Title:               p.Title,
		Positions:           p.Positions,
		SlotLimit:           p.SlotLimit,
		PositionPrices:      prices,
		DefaultPriceKopecks: p.DefaultPrice.Kopecks(),
		Active:              p.Active,
		Scope:               p.Scope,
		Version:             p.Version,
	}
}

func campaignResponse(s promotion.CampaignState) campaignJSON {
	return campaignJSON{
		Title:         s.Title,
		TenantID:      s.TenantID,
		Kind:          s.Kind,
		PlacementCode: s.PlacementCode,
		Position:      s.Position,
		Target: promotionTargetJSON{
			OfferID:    apppromotion.OfferReference(s.Target),
			CategoryID: s.Target.CategoryID,
			StoreID:    s.Target.StoreID,
		},
		Period:          s.Period,
		PriceKopecks:    s.Price.Kopecks(),
		Marking:         s.Marking,
		RejectionReason: s.RejectionReason,
		ID:              s.ID,
		Status:          s.Status,
		Version:         s.Version,
		CreatedAt:       s.CreatedAt,
		UpdatedAt:       s.UpdatedAt,
		Payment: promotionPaymentJSON{
			Status:        s.Payment.Status,
			PaidOn:        s.Payment.PaidOn,
			AmountKopecks: s.Payment.Amount.Kopecks(),
			RefundKopecks: s.Payment.Refund.Kopecks(),
		},
	}
}

func promotionResponse(state apppromotion.Campaign) campaignJSON {
	body := campaignResponse(state.CampaignState)
	body.TenantName = state.Summary.TenantName
	body.Stats.Impressions = state.Summary.Impressions
	body.Stats.Clicks = state.Summary.Clicks
	body.Stats.CTR = state.ClickThroughRate()
	return body
}
