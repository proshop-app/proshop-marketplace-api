package http

import (
	"time"

	appcart "github.com/proshop-app/proshop-marketplace/internal/application/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
)

type cartLineJSON struct {
	Seller          *participant.Seller `json:"seller"`
	OfferID         string              `json:"offerId"`
	URL             string              `json:"url"`
	TenantID        string              `json:"tenantId"`
	ProductID       string              `json:"productId"`
	Name            string              `json:"name"`
	Quantity        int                 `json:"quantity"`
	Price           rubles              `json:"price"`
	Amount          rubles              `json:"amount"`
	BaseAmount      rubles              `json:"baseAmount"`
	Discount        rubles              `json:"discount"`
	DiscountPercent int                 `json:"discountPercent"`
	Issue           *string             `json:"issue"`
	AddedAt         time.Time           `json:"addedAt"`
}

// cartJSON — последний сохранённый снимок корзины; суммы — рубли.
type cartJSON struct {
	Groups    []cartGroupJSON `json:"groups"`
	ID        string          `json:"id"`
	Lines     []cartLineJSON  `json:"lines"`
	Total     rubles          `json:"total"`
	BaseTotal rubles          `json:"baseTotal"`
	Discount  rubles          `json:"discount"`
	Version   int64           `json:"version"`
	ExpiresAt time.Time       `json:"expiresAt"`
}

type cartPromoJSON struct {
	Code     string  `json:"code"`
	Valid    bool    `json:"valid"`
	Discount rubles  `json:"discount"`
	Message  *string `json:"message"`
}

type cartGroupJSON struct {
	TenantID  string         `json:"tenantId"`
	Total     rubles         `json:"total"`
	BaseTotal rubles         `json:"baseTotal"`
	Discount  rubles         `json:"discount"`
	PromoCode *cartPromoJSON `json:"promoCode"`
}

func cartResponse(view appcart.View) cartJSON {
	out := cartJSON{
		ID:        string(view.ID),
		Lines:     make([]cartLineJSON, 0, len(view.Lines)),
		Groups:    make([]cartGroupJSON, 0, len(view.Groups)),
		Total:     rubles(view.Totals.Total.Kopecks()),
		BaseTotal: rubles(view.Totals.Base.Kopecks()),
		Discount:  rubles(view.Totals.Discount.Kopecks()),
		Version:   view.Version,
		ExpiresAt: view.ExpiresAt.UTC(),
	}
	for _, line := range view.Lines {
		out.Lines = append(out.Lines, cartLineResponse(line))
	}
	for _, group := range view.Groups {
		out.Groups = append(out.Groups, cartGroupJSON{
			TenantID:  string(group.TenantID),
			Total:     rubles(group.Totals.Total.Kopecks()),
			BaseTotal: rubles(group.Totals.Base.Kopecks()),
			Discount:  rubles(group.Totals.Discount.Kopecks()),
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
		Price:           rubles(line.Price.Kopecks()),
		Amount:          rubles(line.Amount.Kopecks()),
		BaseAmount:      rubles(line.Base.Kopecks()),
		Discount:        rubles(line.Discount.Kopecks()),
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
		Discount: rubles(promo.Discount.Kopecks()),
		Message:  promo.Message,
	}
}
