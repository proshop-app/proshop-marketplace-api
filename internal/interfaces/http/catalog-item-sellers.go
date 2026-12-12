package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type itemSellersJSON struct {
	Shops     []itemSellerJSON `json:"shops"`
	NextAfter ids.TenantID     `json:"nextAfter,omitempty"`
}

type itemSellerJSON struct {
	TenantID string             `json:"tenantId"`
	OfferID  string             `json:"offerId"`
	Seller   itemSellerNameJSON `json:"seller"`
	MinPrice httpkit.Rubles     `json:"minPrice"`
	InStock  bool               `json:"inStock"`
}

type itemSellerNameJSON struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

func (h *catalogHandlers) itemSellers(w http.ResponseWriter, r *http.Request) {
	query, err := parseItemSellersQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.queries.ItemSellers(r.Context(), query)
	if err != nil {
		writeError(w, r, err)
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

func parseItemSellersQuery(r *http.Request) (ports.ItemSellersQuery, error) {
	params := r.URL.Query()
	query := ports.ItemSellersQuery{
		ItemID: r.PathValue("itemId"),
		Limit:  ports.MaxItemSellers,
	}
	if limit, supplied := params["limit"]; supplied {
		if len(limit) != 1 {
			return query, appcatalog.ErrInvalidQuery
		}
		size, err := intParam(limit[0])
		if err != nil {
			return query, appcatalog.ErrInvalidQuery.WithMessage("limit — целое число")
		}
		query.Limit = size
	}
	for _, param := range []struct {
		key    string
		target *ids.TenantID
	}{
		{key: "excludeTenantId", target: &query.ExcludeTenantID},
		{key: "after", target: &query.After},
	} {
		if values, supplied := params[param.key]; supplied {
			if len(values) != 1 {
				return query, appcatalog.ErrInvalidQuery
			}
			id, err := ids.ParseTenantID(values[0])
			if err != nil {
				return query, appcatalog.ErrInvalidQuery.WithMessage("недопустимый идентификатор магазина")
			}
			*param.target = id
		}
	}
	return query, nil
}
