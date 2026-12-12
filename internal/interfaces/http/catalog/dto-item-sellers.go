package catalog

import (
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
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
