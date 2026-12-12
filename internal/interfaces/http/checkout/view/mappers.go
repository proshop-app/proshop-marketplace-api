package view

import (
	"strconv"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// Selection переводит выбранный способ доставки в транспортное представление.
func Selection(d checkout.Selection) SelectionJSON {
	return SelectionJSON{
		Carrier:         string(d.Carrier),
		PickupPointCode: d.PickupPointCode,
		RegionCode:      d.RegionCode,
		City:            d.City,
		Address:         d.Address,
	}
}

// Checkout переводит снимок покупки в публичный ответ.
func Checkout(state appcheckout.View) CheckoutJSON {
	out := CheckoutJSON{
		Carriers:             supportedCarrierCodes(),
		PaymentStarted:       state.PaymentStarted,
		ConfirmationRequired: state.ConfirmationRequired,
		ID:                   string(state.ID),
		Recipient:            state.Recipient,
		PaidTotal:            httpkit.Rubles(state.Paid.Kopecks()),
		BaseTotal:            httpkit.Rubles(state.Base.Kopecks()),
		Discount:             httpkit.Rubles(state.Discount.Kopecks()),
		Number:               strconv.FormatInt(state.Number, 10),
		CreationComplete:     state.CreationComplete,
		Status:               string(state.Status),
		Groups:               make([]checkoutGroupJSON, 0, len(state.GroupViews)),
		GoodsTotal:           httpkit.Rubles(state.GoodsTotal.Kopecks()),
		DeliveryTotal:        httpkit.Rubles(state.DeliveryTotal.Kopecks()),
		Total:                httpkit.Rubles(state.Total.Kopecks()),
		PayableTotal:         httpkit.Rubles(state.Payable.Kopecks()),
		Version:              state.Version,
		CreatedAt:            state.CreatedAt.UTC(),
		UpdatedAt:            state.UpdatedAt.UTC(),
	}

	if !state.ConfirmedAt.IsZero() {
		confirmed := state.ConfirmedAt.UTC()
		out.ConfirmedAt = &confirmed
	}

	if d := state.Delivery; d != nil {
		selection := Selection(*d)
		out.Delivery = &selection
	}

	for _, group := range state.GroupViews {
		out.Groups = append(out.Groups, Group(group))
	}
	return out
}

// Group переводит группу покупки в публичное представление.
func Group(group appcheckout.GroupView) checkoutGroupJSON {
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
		BaseTotal:                 httpkit.Rubles(group.Base.Kopecks()),
		Discount:                  httpkit.Rubles(group.Discount.Kopecks()),
		Total:                     httpkit.Rubles(group.Total.Kopecks()),
		Quote:                     checkoutQuoteResponse(group.Quote),
		Goods:                     httpkit.Rubles(group.Goods.Kopecks()),
		Status:                    group.Status,
		OrderID:                   group.OrderID,
		OrderNumber:               group.OrderNumber,
		Steps:                     append([]checkout.OrderStep{}, group.Steps...),
		DeliveryPrice:             httpkit.Rubles(group.DeliveryPrice.Kopecks()),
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
				Price:     httpkit.Rubles(change.Price.Kopecks()),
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
			Price:           httpkit.Rubles(line.Price.Kopecks()),
			Amount:          httpkit.Rubles(line.Amount.Kopecks()),
			BaseAmount:      httpkit.Rubles(line.Base.Kopecks()),
			Discount:        httpkit.Rubles(line.Discount.Kopecks()),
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
