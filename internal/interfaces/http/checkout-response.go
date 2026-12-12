package http

import (
	"strconv"
	"time"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type trackingJSON struct {
	Carrier string  `json:"carrier"`
	Number  *string `json:"number"`
	URL     string  `json:"url"`
}

type checkoutLineJSON struct {
	OfferID         string `json:"offerId"`
	URL             string `json:"url"`
	ProductID       string `json:"productId"`
	Name            string `json:"name"`
	Quantity        int    `json:"quantity"`
	Price           rubles `json:"price"`
	Amount          rubles `json:"amount"`
	BaseAmount      rubles `json:"baseAmount"`
	Discount        rubles `json:"discount"`
	DiscountPercent int    `json:"discountPercent"`
}

type quoteJSON struct {
	Status    string    `json:"status"`
	Reason    string    `json:"reason,omitempty"`
	BuyerCost rubles    `json:"buyerCost"`
	MinDays   int       `json:"minDays"`
	MaxDays   int       `json:"maxDays"`
	ExpiresAt time.Time `json:"expiresAt"`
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
	BaseTotal                 rubles               `json:"baseTotal"`
	Discount                  rubles               `json:"discount"`
	Total                     rubles               `json:"total"`
	Goods                     rubles               `json:"goods"`
	Quote                     *quoteJSON           `json:"quote"`
	Status                    checkout.GroupStatus `json:"status"`
	OrderID                   string               `json:"orderId,omitempty"`
	OrderNumber               string               `json:"orderNumber,omitempty"`
	Steps                     []checkout.OrderStep `json:"steps"`
	ExpiresAt                 *time.Time           `json:"expiresAt,omitempty"`
	DeliveryPrice             rubles               `json:"deliveryPrice"`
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
	ProductID ids.ProductID `json:"productId"`
	Price     rubles        `json:"price"`
}

type selectionJSON struct {
	RegionCode      string `json:"regionCode"`
	Carrier         string `json:"carrier"`
	PickupPointCode string `json:"pickupPointCode"`
	City            string `json:"city"`
	Address         string `json:"address"`
}

// checkoutJSON — покупка; суммы — рубли из согласованного снимка, номер — строкой: это обозначение, не величина.
type checkoutJSON struct {
	Recipient            *checkout.Contact   `json:"recipient,omitempty"`
	Carriers             []string            `json:"carriers"`
	ConfirmationRequired bool                `json:"confirmationRequired"`
	PaymentStarted       bool                `json:"paymentStarted"`
	CreationComplete     bool                `json:"creationComplete"`
	ID                   string              `json:"id"`
	Number               string              `json:"number"`
	Status               string              `json:"status"`
	Groups               []checkoutGroupJSON `json:"groups"`
	Delivery             *selectionJSON      `json:"delivery"`
	BaseTotal            rubles              `json:"baseTotal"`
	Discount             rubles              `json:"discount"`
	PaidTotal            rubles              `json:"paidTotal"`
	GoodsTotal           rubles              `json:"goodsTotal"`
	DeliveryTotal        rubles              `json:"deliveryTotal"`
	Total                rubles              `json:"total"`
	PayableTotal         rubles              `json:"payableTotal"`
	Version              int64               `json:"version"`
	CreatedAt            time.Time           `json:"createdAt"`
	UpdatedAt            time.Time           `json:"updatedAt"`
	ConfirmedAt          *time.Time          `json:"confirmedAt"`
}

type returnLineJSON struct {
	OfferID  string `json:"offerId"`
	Quantity int    `json:"quantity"`
}

func toSelectionJSON(d checkout.Selection) selectionJSON {
	return selectionJSON{
		Carrier:         string(d.Carrier),
		PickupPointCode: d.PickupPointCode,
		RegionCode:      d.RegionCode,
		City:            d.City,
		Address:         d.Address,
	}
}

func checkoutResponse(state appcheckout.View) checkoutJSON {
	out := checkoutJSON{
		Carriers:             supportedCarrierCodes(),
		PaymentStarted:       state.PaymentStarted,
		ConfirmationRequired: state.ConfirmationRequired,
		ID:                   string(state.ID),
		Recipient:            state.Recipient,
		PaidTotal:            rubles(state.Paid.Kopecks()),
		BaseTotal:            rubles(state.Base.Kopecks()),
		Discount:             rubles(state.Discount.Kopecks()),
		Number:               strconv.FormatInt(state.Number, 10),
		CreationComplete:     state.CreationComplete,
		Status:               string(state.Status),
		Groups:               make([]checkoutGroupJSON, 0, len(state.GroupViews)),
		GoodsTotal:           rubles(state.GoodsTotal.Kopecks()),
		DeliveryTotal:        rubles(state.DeliveryTotal.Kopecks()),
		Total:                rubles(state.Total.Kopecks()),
		PayableTotal:         rubles(state.Payable.Kopecks()),
		Version:              state.Version,
		CreatedAt:            state.CreatedAt.UTC(),
		UpdatedAt:            state.UpdatedAt.UTC(),
	}

	if !state.ConfirmedAt.IsZero() {
		confirmed := state.ConfirmedAt.UTC()
		out.ConfirmedAt = &confirmed
	}

	if d := state.Delivery; d != nil {
		selection := toSelectionJSON(*d)
		out.Delivery = &selection
	}

	for _, group := range state.GroupViews {
		out.Groups = append(out.Groups, checkoutGroupResponse(group))
	}
	return out
}

func checkoutGroupResponse(group appcheckout.GroupView) checkoutGroupJSON {
	g := checkoutGroupJSON{
		MoneyRefundSummary:        group.MoneyRefundSummary,
		UnclaimedMoneyRefund:      group.UnclaimedMoneyRefund,
		TenantID:                  string(group.TenantID),
		Carriers:                  append([]string{}, group.Carriers...),
		Regions:                   append([]string{}, group.Regions...),
		ReconciliationRequired:    group.ReconciliationRequired,
		CreationStatus:            creationStatus(group.CreationResult()),
		ExternalCheckoutID:        group.ExternalCheckoutID,
		Seller:                    group.Seller,
		Lines:                     checkoutLineResponses(group.LineViews),
		BaseTotal:                 rubles(group.Base.Kopecks()),
		Discount:                  rubles(group.Discount.Kopecks()),
		Total:                     rubles(group.Total.Kopecks()),
		Quote:                     checkoutQuoteResponse(group.Quote),
		Goods:                     rubles(group.Goods.Kopecks()),
		Status:                    group.Status,
		OrderID:                   group.OrderID,
		OrderNumber:               group.OrderNumber,
		Steps:                     append([]checkout.OrderStep{}, group.Steps...),
		DeliveryPrice:             rubles(group.DeliveryPrice.Kopecks()),
		Reason:                    group.Reason,
		PaymentHold:               group.PaymentHold,
		Tracking:                  trackingResponse(group.Tracking),
		ReturnFailed:              group.ReturnFailed,
		ReturnReason:              group.ReturnReason,
		PollFailures:              group.PollFailures,
		NextPollAt:                group.NextPollAt,
		CreateFailures:            group.CreateFailures,
		LastErrorCode:             group.LastErrorCode,
		CancellationAttempts:      group.CancellationAttempts,
		CancellationLastErrorCode: group.CancellationLastErrorCode,
		CreateExhausted:           group.CreateExhausted,
	}

	for _, change := range group.CurrentPrices {
		g.CurrentPrices = append(
			g.CurrentPrices,
			priceChangeJSON{
				ProductID: change.ProductID,
				Price:     rubles(change.Price.Kopecks()),
			},
		)
	}

	for _, remaining := range group.ReturnRemaining {
		g.ReturnRemaining = append(
			g.ReturnRemaining,
			returnLineJSON{
				OfferID:  remaining.Offer.String(),
				Quantity: remaining.Quantity,
			},
		)
	}
	if !group.CreationDeadline.IsZero() {
		deadline := group.CreationDeadline
		g.CreationDeadline = &deadline
	}
	if !group.PaymentDeadline().IsZero() {
		expires := group.PaymentDeadline()
		g.ExpiresAt = &expires
	}
	return g
}

func checkoutLineResponses(source []appcheckout.LineView) []checkoutLineJSON {
	var lines []checkoutLineJSON
	for _, line := range source {
		lines = append(lines, checkoutLineJSON{
			OfferID:         line.Offer.String(),
			URL:             line.URL,
			ProductID:       string(line.Offer.Product),
			Name:            line.Name,
			Quantity:        line.Quantity,
			Price:           rubles(line.Price.Kopecks()),
			Amount:          rubles(line.Amount.Kopecks()),
			BaseAmount:      rubles(line.Base.Kopecks()),
			Discount:        rubles(line.Discount.Kopecks()),
			DiscountPercent: line.Percent,
		})
	}
	return lines
}

func checkoutQuoteResponse(quote *delivery.Quote) *quoteJSON {
	if quote == nil {
		return nil
	}
	return &quoteJSON{
		Status:    string(quote.Status),
		Reason:    quote.Reason,
		MinDays:   quote.MinDays,
		MaxDays:   quote.MaxDays,
		ExpiresAt: quote.ExpiresAt.UTC(),
	}
}

func trackingResponse(value *checkout.Tracking) *trackingJSON {
	if value == nil {
		return nil
	}
	return &trackingJSON{Carrier: value.Carrier, Number: value.Number, URL: value.URL}
}

func creationStatus(result checkout.CreationResult) string {
	switch result {
	case checkout.CreationPending:
		return "creating"
	case checkout.CreationCreated:
		return "created"
	case checkout.CreationUnconfirmed:
		return "unconfirmed"
	case checkout.CreationRejected:
		return "rejected"
	default:
		return ""
	}
}

func supportedCarrierCodes() []string {
	result := []string{}
	for _, carrier := range delivery.Carriers() {
		result = append(result, string(carrier.Code))
	}
	return result
}
