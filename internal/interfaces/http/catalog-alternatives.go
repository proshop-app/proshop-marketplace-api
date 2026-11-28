package http

import (
	"net/http"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type alternativesJSON struct {
	Shops     []alternativeShopJSON `json:"shops"`
	Total     int                   `json:"total"`
	Truncated bool                  `json:"truncated"`
}

type alternativeShopJSON struct {
	DeliveryAvailable *bool                  `json:"deliveryAvailable,omitempty"`
	Offers            []alternativeOfferJSON `json:"offers"`
	TenantID          string                 `json:"tenantId"`
	Seller            sellerJSON             `json:"seller"`
	MinPrice          rubles                 `json:"minPrice"`
	InStock           bool                   `json:"inStock"`
}

type alternativeOfferJSON struct {
	Axes              []alternativeAxisJSON `json:"axes"`
	ID                string                `json:"id"`
	Image             string                `json:"image,omitempty"`
	Price             rubles                `json:"price"`
	BasePrice         rubles                `json:"basePrice"`
	Available         int                   `json:"available"`
	InStock           bool                  `json:"inStock"`
	CheckoutAvailable bool                  `json:"checkoutAvailable"`
}

type alternativeAxisJSON struct {
	Code  string `json:"code"`
	Value string `json:"value"`
}

func (h *catalogHandlers) alternatives(w http.ResponseWriter, r *http.Request) {
	if err := validateDeliveryContext(r); err != nil {
		writeError(w, r, err)
		return
	}
	id, err := ids.ParseOfferID(r.PathValue("offerId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.alternativeQueries.Alternatives(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", publicCatalogCacheControl)
	writeJSON(w, http.StatusOK, alternativesResponse(result, r))
}

func alternativesResponse(result appcatalog.Alternatives, r *http.Request) alternativesJSON {
	body := alternativesJSON{
		Shops:     make([]alternativeShopJSON, 0, len(result.Shops)),
		Total:     result.Total,
		Truncated: result.Truncated,
	}
	for _, shop := range result.Shops {
		first := shop.Offers[0]
		item := alternativeShopJSON{
			TenantID: shop.TenantID,
			Seller: sellerJSON{
				Slug:     first.SellerSlug,
				Name:     first.SellerName,
				Delivery: first.Delivery.Clone(),
			},
			Offers:            make([]alternativeOfferJSON, 0, len(shop.Offers)),
			MinPrice:          rubles(shop.MinPrice),
			InStock:           shop.InStock,
			DeliveryAvailable: deliveryAvailability(first.Delivery, r),
		}
		for _, offer := range shop.Offers {
			item.Offers = append(item.Offers, alternativeOfferResponse(offer))
		}
		body.Shops = append(body.Shops, item)
	}
	return body
}

func alternativeOfferResponse(offer ports.OfferDocument) alternativeOfferJSON {
	body := alternativeOfferJSON{
		Axes:              []alternativeAxisJSON{},
		ID:                offer.ID,
		Image:             offer.Image,
		Price:             rubles(offer.Price),
		BasePrice:         rubles(offer.BasePrice),
		Available:         offer.Available,
		InStock:           offer.InStock,
		CheckoutAvailable: offer.CheckoutAvailable,
	}
	if offer.Variants != nil {
		for _, axis := range offer.Variants.Axes {
			body.Axes = append(body.Axes, alternativeAxisJSON{Code: axis.Code, Value: axis.Value})
		}
	}
	return body
}
