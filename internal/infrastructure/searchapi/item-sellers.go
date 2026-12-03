package searchapi

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

type itemSellersRequest struct {
	ItemID          string       `json:"itemId"`
	ExcludeTenantID ids.TenantID `json:"excludeTenantId,omitempty"`
	After           ids.TenantID `json:"after,omitempty"`
	Limit           int          `json:"limit"`
}

type itemSeller struct {
	TenantID   string `json:"tenantId"`
	ProductID  string `json:"productId"`
	SellerSlug string `json:"sellerSlug"`
	SellerName string `json:"sellerName"`
	MinPrice   int64  `json:"minPrice"`
	InStock    bool   `json:"inStock"`
}

type itemSellersPage struct {
	Shops     []itemSeller `json:"shops"`
	NextAfter ids.TenantID `json:"nextAfter"`
}

// ItemSellers читает одну страницу продавцов из поискового сервиса.
func (x *Index) ItemSellers(ctx context.Context, query ports.ItemSellersQuery) (ports.ItemSellersPage, error) {
	var reply itemSellersPage
	request := itemSellersRequest(query)
	if _, err := x.read(ctx, "/items/sellers", request, &reply); err != nil {
		return ports.ItemSellersPage{}, err
	}
	if reply.Shops == nil || len(reply.Shops) > query.Limit {
		return ports.ItemSellersPage{}, ErrUnavailable.WithMessage("поиск вернул некорректную страницу магазинов")
	}
	page := ports.ItemSellersPage{
		Shops:     make([]ports.ItemSeller, 0, len(reply.Shops)),
		NextAfter: reply.NextAfter,
	}
	after := query.After
	for _, shop := range reply.Shops {
		id, err := ids.ParseOfferID(shop.TenantID + "~" + shop.ProductID)
		if err != nil || id.Tenant <= after || id.Tenant == query.ExcludeTenantID || shop.MinPrice < 0 {
			return ports.ItemSellersPage{}, ErrUnavailable.WithMessage("поиск вернул некорректного продавца")
		}
		after = id.Tenant
		page.Shops = append(page.Shops, ports.ItemSeller{
			OfferID:    id,
			SellerSlug: shop.SellerSlug,
			SellerName: shop.SellerName,
			MinPrice:   money.FromKopecks(shop.MinPrice),
			InStock:    shop.InStock,
		})
	}
	if reply.NextAfter != "" && (len(page.Shops) != query.Limit || reply.NextAfter != after) {
		return ports.ItemSellersPage{}, ErrUnavailable.WithMessage("поиск вернул некорректный курсор магазинов")
	}
	return page, nil
}
