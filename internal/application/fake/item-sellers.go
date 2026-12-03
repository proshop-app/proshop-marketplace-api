package fake

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

// ItemSellers передаёт запрос настроенному тестовому обработчику.
func (x *Index) ItemSellers(ctx context.Context, query ports.ItemSellersQuery) (ports.ItemSellersPage, error) {
	if x.ReadItemSellers != nil {
		return x.ReadItemSellers(ctx, query)
	}
	return ports.ItemSellersPage{Shops: []ports.ItemSeller{}}, nil
}
