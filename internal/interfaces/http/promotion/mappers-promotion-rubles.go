package promotion

import (
	"net/http"

	apppromotion "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func campaignMoneyResponse(r *http.Request, state apppromotion.Campaign) any {
	legacy := promotionResponse(state)
	if internalMoneyContract(r) {
		return legacy
	}
	payment := promotionPaymentRublesJSON{
		Status:       legacy.Payment.Status,
		PaidOn:       legacy.Payment.PaidOn,
		AmountRubles: httpkit.Rubles(legacy.Payment.AmountKopecks),
		RefundRubles: httpkit.Rubles(legacy.Payment.RefundKopecks),
	}
	return campaignRublesJSON{
		Title:           legacy.Title,
		TenantID:        legacy.TenantID,
		Kind:            legacy.Kind,
		PlacementCode:   legacy.PlacementCode,
		Position:        legacy.Position,
		Target:          legacy.Target,
		Creative:        legacy.Creative,
		Period:          legacy.Period,
		PriceRubles:     httpkit.Rubles(legacy.PriceKopecks),
		Marking:         legacy.Marking,
		ID:              legacy.ID,
		TenantName:      legacy.TenantName,
		Payment:         payment,
		Status:          legacy.Status,
		Version:         legacy.Version,
		CreatedAt:       legacy.CreatedAt,
		UpdatedAt:       legacy.UpdatedAt,
		RejectionReason: legacy.RejectionReason,
		Stats:           legacy.Stats,
	}
}

func placementMoneyResponse(r *http.Request, state promotion.PlacementState) any {
	if internalMoneyContract(r) {
		return placementResponse(state)
	}
	prices := make(map[int]httpkit.Rubles, len(state.PositionPrices))
	for position, value := range state.PositionPrices {
		prices[position] = httpkit.Rubles(value.Kopecks())
	}
	return promotionPlacementRublesJSON{
		Code:               state.Code,
		Surface:            state.Surface,
		Title:              state.Title,
		Positions:          state.Positions,
		SlotLimit:          state.SlotLimit,
		PositionPrices:     prices,
		DefaultPriceRubles: httpkit.Rubles(state.DefaultPrice.Kopecks()),
		Active:             state.Active,
		Scope:              state.Scope,
		Version:            state.Version,
		Banner:             promotion.TemplateOf(state.Code),
	}
}

func overviewMoneyResponse(state apppromotion.Overview) promotionOverviewJSON {
	days := make([]promotionRevenueDayJSON, 0, len(state.RevenueByDay))
	for _, day := range state.RevenueByDay {
		days = append(days, promotionRevenueDayJSON{Day: day.Day, Rubles: httpkit.Rubles(day.Kopecks)})
	}
	return promotionOverviewJSON{
		Period:          state.Period,
		RevenueRubles:   httpkit.Rubles(state.RevenueKopecks),
		ActiveCampaigns: state.ActiveCampaigns,
		TotalCampaigns:  state.TotalCampaigns,
		Fill:            state.Fill,
		Placements:      state.Placements,
		ReviewQueue:     state.ReviewQueue,
		RevenueByDay:    days,
		TrafficByDay:    state.TrafficByDay,
	}
}
