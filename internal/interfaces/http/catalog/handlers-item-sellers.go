package catalog

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func (h *Handlers) itemSellers(w http.ResponseWriter, r *http.Request) {
	query, err := parseItemSellersQuery(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	page, err := h.queries.ItemSellers(r.Context(), query)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	body := itemSellersJSON{
		Shops:     make([]itemSellerJSON, 0, len(page.Shops)),
		NextAfter: page.NextAfter,
	}
	for _, shop := range page.Shops {
		body.Shops = append(body.Shops, itemSellerJSON{
			TenantID: string(shop.OfferID.Tenant),
			OfferID:  shop.OfferID.String(),
			Seller: itemSellerNameJSON{
				Slug: shop.SellerSlug,
				Name: shop.SellerName,
			},
			MinPrice: httpkit.Rubles(shop.MinPrice.Kopecks()),
			InStock:  shop.InStock,
		})
	}
	w.Header().Set("Cache-Control", httpkit.PublicCatalogCacheControl)
	httpkit.WriteJSON(w, http.StatusOK, body)
}
