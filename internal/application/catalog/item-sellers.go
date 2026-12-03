package catalog

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

// ItemSellers читает страницу магазинов по номеру товара.
func (q *Queries) ItemSellers(ctx context.Context, query ports.ItemSellersQuery) (ports.ItemSellersPage, error) {
	if _, err := taxonomy.ParseItemID(query.ItemID); err != nil {
		return ports.ItemSellersPage{}, ErrInvalidQuery.WithMessage("недопустимый номер товара площадки")
	}
	if query.Limit < 1 || query.Limit > ports.MaxItemSellers {
		return ports.ItemSellersPage{}, ErrInvalidQuery.WithMessage("недопустимый размер страницы магазинов")
	}
	return q.index.ItemSellers(ctx, query)
}
