package http

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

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
	Price           httpkit.Rubles      `json:"price"`
	Amount          httpkit.Rubles      `json:"amount"`
	BaseAmount      httpkit.Rubles      `json:"baseAmount"`
	Discount        httpkit.Rubles      `json:"discount"`
	DiscountPercent int                 `json:"discountPercent"`
	Issue           *string             `json:"issue"`
	AddedAt         time.Time           `json:"addedAt"`
}

// cartJSON — последний сохранённый снимок корзины; суммы — рубли.
type cartJSON struct {
	Groups    []cartGroupJSON `json:"groups"`
	ID        string          `json:"id"`
	Lines     []cartLineJSON  `json:"lines"`
	Total     httpkit.Rubles  `json:"total"`
	BaseTotal httpkit.Rubles  `json:"baseTotal"`
	Discount  httpkit.Rubles  `json:"discount"`
	Version   int64           `json:"version"`
	ExpiresAt time.Time       `json:"expiresAt"`
}

type cartPromoJSON struct {
	Code     string         `json:"code"`
	Valid    bool           `json:"valid"`
	Discount httpkit.Rubles `json:"discount"`
	Message  *string        `json:"message"`
}

type cartGroupJSON struct {
	TenantID  string         `json:"tenantId"`
	Total     httpkit.Rubles `json:"total"`
	BaseTotal httpkit.Rubles `json:"baseTotal"`
	Discount  httpkit.Rubles `json:"discount"`
	PromoCode *cartPromoJSON `json:"promoCode"`
}

func cartResponse(view appcart.View) cartJSON {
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
