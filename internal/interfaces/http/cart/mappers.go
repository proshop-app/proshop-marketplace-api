package cart

import (
	appcart "github.com/proshop-app/proshop-marketplace/internal/application/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// Response переводит снимок корзины в публичное представление.
func Response(view appcart.View) cartJSON {
	out := cartJSON{
		ID:        string(view.ID),
		Lines:     make([]cartLineJSON, 0, len(view.Lines)),
		Groups:    make([]cartGroupJSON, 0, len(view.Groups)),
		Total:     httpkit.Rubles(view.Totals.Total.Kopecks()),
		BaseTotal: httpkit.Rubles(view.Totals.Base.Kopecks()),
		Discount:  httpkit.Rubles(view.Totals.Discount.Kopecks()),
		Version:   view.Version,
		ExpiresAt: view.ExpiresAt.UTC(),
	}
	for _, line := range view.Lines {
		out.Lines = append(out.Lines, cartLineResponse(line))
	}
	for _, group := range view.Groups {
		out.Groups = append(out.Groups, cartGroupJSON{
			TenantID:  string(group.TenantID),
			Total:     httpkit.Rubles(group.Totals.Total.Kopecks()),
			BaseTotal: httpkit.Rubles(group.Totals.Base.Kopecks()),
			Discount:  httpkit.Rubles(group.Totals.Discount.Kopecks()),
			PromoCode: cartPromoResponse(group.PromoCode),
		})
	}
	return out
}

func cartLineResponse(line appcart.LineView) cartLineJSON {
	var issue *string
	if line.Issue != cart.IssueNone {
		value := string(line.Issue)
		issue = &value
	}
	return cartLineJSON{
		Seller:          line.Seller,
		OfferID:         line.Offer.String(),
		URL:             line.URL,
		TenantID:        string(line.Offer.Tenant),
		ProductID:       string(line.Offer.Product),
		Name:            line.Name,
		Quantity:        line.Quantity,
		Price:           httpkit.Rubles(line.Price.Kopecks()),
		Amount:          httpkit.Rubles(line.Amount.Kopecks()),
		BaseAmount:      httpkit.Rubles(line.Base.Kopecks()),
		Discount:        httpkit.Rubles(line.Discount.Kopecks()),
		DiscountPercent: line.Percent,
		Issue:           issue,
		AddedAt:         line.AddedAt.UTC(),
	}
}

func cartPromoResponse(promo *cart.PromoCode) *cartPromoJSON {
	if promo == nil {
		return nil
	}
	return &cartPromoJSON{
		Code:     promo.Code,
		Valid:    promo.Valid,
		Discount: httpkit.Rubles(promo.Discount.Kopecks()),
		Message:  promo.Message,
	}
}
