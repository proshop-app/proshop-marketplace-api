package promotion

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type promotionTargetJSON struct {
	OfferID    string `json:"offerId"`
	CategoryID string `json:"categoryId,omitempty"`
	SaleID     string `json:"saleId,omitempty"`
	StoreID    string `json:"storeId,omitempty"`
}

type promotionRefundJSON struct {
	AmountKopecks int64  `json:"amountKopecks"`
	On            string `json:"on"`
	Document      string `json:"document,omitempty"`
	Note          string `json:"note,omitempty"`
}

type promotionPaymentJSON struct {
	Refund        *promotionRefundJSON    `json:"refund,omitempty"`
	Status        promotion.PaymentStatus `json:"status"`
	PaidOn        string                  `json:"paidOn,omitempty"`
	AmountKopecks int64                   `json:"amountKopecks,omitempty"`
	Document      string                  `json:"document,omitempty"`
	Note          string                  `json:"note,omitempty"`
}

type campaignJSON struct {
	Title           string               `json:"title"`
	TenantID        ids.TenantID         `json:"tenantId"`
	Kind            promotion.Kind       `json:"kind"`
	PlacementCode   string               `json:"placementCode"`
	Position        int                  `json:"position"`
	Target          promotionTargetJSON  `json:"target"`
	Period          promotion.Period     `json:"period"`
	PriceKopecks    int64                `json:"priceKopecks"`
	Marking         promotion.Marking    `json:"marking"`
	ID              ids.UUID             `json:"id"`
	TenantName      string               `json:"tenantName"`
	Payment         promotionPaymentJSON `json:"payment"`
	Status          promotion.Status     `json:"status"`
	Version         int64                `json:"version"`
	CreatedAt       time.Time            `json:"createdAt"`
	UpdatedAt       time.Time            `json:"updatedAt"`
	RejectionReason string               `json:"rejectionReason,omitempty"`
	Stats           promotionSummary     `json:"stats"`
}

type promotionSummary struct {
	Impressions int64   `json:"impressions"`
	Clicks      int64   `json:"clicks"`
	CTR         float64 `json:"ctr"`
}
