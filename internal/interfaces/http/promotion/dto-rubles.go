package promotion

import (
	"time"

	apppromotion "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Отдельные DTO сохраняют служебный контракт магазина в целых копейках.
type promotionRefundRublesJSON struct {
	AmountRubles httpkit.Rubles `json:"amountRubles"`
	On           string         `json:"on"`
	Document     string         `json:"document,omitempty"`
	Note         string         `json:"note,omitempty"`
}

type promotionPaymentRublesJSON struct {
	Refund       *promotionRefundRublesJSON `json:"refund,omitempty"`
	Status       promotion.PaymentStatus    `json:"status"`
	PaidOn       string                     `json:"paidOn,omitempty"`
	AmountRubles httpkit.Rubles             `json:"amountRubles,omitempty"`
	Document     string                     `json:"document,omitempty"`
	Note         string                     `json:"note,omitempty"`
}

type campaignRublesJSON struct {
	Title           string                     `json:"title"`
	TenantID        ids.TenantID               `json:"tenantId"`
	Kind            promotion.Kind             `json:"kind"`
	PlacementCode   string                     `json:"placementCode"`
	Position        int                        `json:"position"`
	Target          promotionTargetJSON        `json:"target"`
	Period          promotion.Period           `json:"period"`
	PriceRubles     httpkit.Rubles             `json:"priceRubles"`
	Marking         promotion.Marking          `json:"marking"`
	ID              ids.UUID                   `json:"id"`
	TenantName      string                     `json:"tenantName"`
	Payment         promotionPaymentRublesJSON `json:"payment"`
	Status          promotion.Status           `json:"status"`
	Version         int64                      `json:"version"`
	CreatedAt       time.Time                  `json:"createdAt"`
	UpdatedAt       time.Time                  `json:"updatedAt"`
	RejectionReason string                     `json:"rejectionReason,omitempty"`
	Stats           promotionSummary           `json:"stats"`
}

type promotionPlacementRublesJSON struct {
	Code               string                 `json:"code"`
	Surface            string                 `json:"surface"`
	Title              string                 `json:"title"`
	Positions          []int                  `json:"positions"`
	SlotLimit          int                    `json:"slotLimit"`
	PositionPrices     map[int]httpkit.Rubles `json:"positionPrices"`
	DefaultPriceRubles httpkit.Rubles         `json:"defaultPriceRubles"`
	Active             bool                   `json:"active"`
	Scope              promotion.Scope        `json:"scope"`
	Version            int64                  `json:"version"`
	ExpectedVersion    int64                  `json:"expectedVersion,omitempty"`
}

type promotionDecisionRublesInput struct {
	Refund          promotionRefundRublesJSON  `json:"refund"`
	Action          promotion.Action           `json:"action"`
	ExpectedVersion int64                      `json:"expectedVersion"`
	Note            string                     `json:"note"`
	ERID            string                     `json:"erid"`
	Payment         promotionPaymentRublesJSON `json:"payment"`
}

type promotionRevenueDayJSON struct {
	Day    string         `json:"day"`
	Rubles httpkit.Rubles `json:"rubles"`
}

type promotionOverviewJSON struct {
	Period          promotion.Period             `json:"period"`
	RevenueRubles   httpkit.Rubles               `json:"revenueRubles"`
	ActiveCampaigns int                          `json:"activeCampaigns"`
	TotalCampaigns  int                          `json:"totalCampaigns"`
	Fill            apppromotion.Fill            `json:"fill"`
	Placements      []apppromotion.PlacementFill `json:"placements"`
	ReviewQueue     int                          `json:"reviewQueue"`
	RevenueByDay    []promotionRevenueDayJSON    `json:"revenueByDay"`
	TrafficByDay    []apppromotion.TrafficDay    `json:"trafficByDay"`
}
