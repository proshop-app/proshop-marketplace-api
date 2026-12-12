// Package view собирает транспортные представления покупок.
package view

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type trackingJSON struct {
	Carrier string  `json:"carrier"`
	Number  *string `json:"number"`
	URL     string  `json:"url"`
}

type checkoutLineJSON struct {
	OfferID         string         `json:"offerId"`
	URL             string         `json:"url"`
	ProductID       string         `json:"productId"`
	Name            string         `json:"name"`
	Quantity        int            `json:"quantity"`
	Price           httpkit.Rubles `json:"price"`
	Amount          httpkit.Rubles `json:"amount"`
	BaseAmount      httpkit.Rubles `json:"baseAmount"`
	Discount        httpkit.Rubles `json:"discount"`
	DiscountPercent int            `json:"discountPercent"`
}

type quoteJSON struct {
	Status    string         `json:"status"`
	Reason    string         `json:"reason,omitempty"`
	BuyerCost httpkit.Rubles `json:"buyerCost"`
	MinDays   int            `json:"minDays"`
	MaxDays   int            `json:"maxDays"`
	ExpiresAt time.Time      `json:"expiresAt"`
}

type checkoutGroupJSON struct {
	MoneyRefundSummary        *moneyrefund.Summary `json:"moneyRefundSummary,omitempty"`
	UnclaimedMoneyRefund      *moneyrefund.Public  `json:"unclaimedMoneyRefund,omitempty"`
	PaymentHold               string               `json:"paymentHold,omitempty"`
	Regions                   []string             `json:"regions"`
	Carriers                  []string             `json:"carriers"`
	CreationStatus            string               `json:"creationStatus,omitempty"`
	ReconciliationRequired    bool                 `json:"reconciliationRequired"`
	CreationDeadline          *time.Time           `json:"creationDeadline,omitempty"`
	Seller                    *participant.Seller  `json:"seller"`
	Tracking                  *trackingJSON        `json:"tracking"`
	TenantID                  string               `json:"tenantId"`
	ExternalCheckoutID        string               `json:"externalCheckoutId"`
	Lines                     []checkoutLineJSON   `json:"lines"`
	BaseTotal                 httpkit.Rubles       `json:"baseTotal"`
	Discount                  httpkit.Rubles       `json:"discount"`
	Total                     httpkit.Rubles       `json:"total"`
	Goods                     httpkit.Rubles       `json:"goods"`
	Quote                     *quoteJSON           `json:"quote"`
	Status                    checkout.GroupStatus `json:"status"`
	OrderID                   string               `json:"orderId,omitempty"`
	OrderNumber               string               `json:"orderNumber,omitempty"`
	Steps                     []checkout.OrderStep `json:"steps"`
	ExpiresAt                 *time.Time           `json:"expiresAt,omitempty"`
	DeliveryPrice             httpkit.Rubles       `json:"deliveryPrice"`
	Reason                    string               `json:"reason,omitempty"`
	CurrentPrices             []priceChangeJSON    `json:"currentPrices,omitempty"`
	ReturnFailed              bool                 `json:"returnFailed"`
	ReturnReason              string               `json:"returnReason,omitempty"`
	ReturnRemaining           []returnLineJSON     `json:"returnRemaining,omitempty"`
	PollFailures              int                  `json:"pollFailures"`
	NextPollAt                time.Time            `json:"nextPollAt"`
	CancellationAttempts      int                  `json:"cancellationAttempts"`
	CancellationLastErrorCode string               `json:"cancellationLastErrorCode,omitempty"`
	LastErrorCode             string               `json:"lastErrorCode,omitempty"`
	CreateFailures            int                  `json:"createFailures"`
	CreateExhausted           bool                 `json:"createExhausted"`
}

type priceChangeJSON struct {
	ProductID ids.ProductID  `json:"productId"`
	Price     httpkit.Rubles `json:"price"`
}

// SelectionJSON содержит выбранный способ доставки и адрес.
type SelectionJSON struct {
	RegionCode      string `json:"regionCode"`
	Carrier         string `json:"carrier"`
	PickupPointCode string `json:"pickupPointCode"`
	City            string `json:"city"`
	Address         string `json:"address"`
}

// CheckoutJSON — покупка; суммы — рубли из согласованного снимка, номер — строкой: это обозначение, не величина.
type CheckoutJSON struct {
	Recipient            *checkout.Contact   `json:"recipient,omitempty"`
	Carriers             []string            `json:"carriers"`
	ConfirmationRequired bool                `json:"confirmationRequired"`
	PaymentStarted       bool                `json:"paymentStarted"`
	CreationComplete     bool                `json:"creationComplete"`
	ID                   string              `json:"id"`
	Number               string              `json:"number"`
	Status               string              `json:"status"`
	Groups               []checkoutGroupJSON `json:"groups"`
	Delivery             *SelectionJSON      `json:"delivery"`
	BaseTotal            httpkit.Rubles      `json:"baseTotal"`
	Discount             httpkit.Rubles      `json:"discount"`
	PaidTotal            httpkit.Rubles      `json:"paidTotal"`
	GoodsTotal           httpkit.Rubles      `json:"goodsTotal"`
	DeliveryTotal        httpkit.Rubles      `json:"deliveryTotal"`
	Total                httpkit.Rubles      `json:"total"`
	PayableTotal         httpkit.Rubles      `json:"payableTotal"`
	Version              int64               `json:"version"`
	CreatedAt            time.Time           `json:"createdAt"`
	UpdatedAt            time.Time           `json:"updatedAt"`
	ConfirmedAt          *time.Time          `json:"confirmedAt"`
}

type returnLineJSON struct {
	OfferID  string `json:"offerId"`
	Quantity int    `json:"quantity"`
}
