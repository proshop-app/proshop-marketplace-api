package postgres

import (
	"context"

	"gorm.io/gorm"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Ранжируем по актуальному остатку и цене, сохраняя точное число магазинов
// до LIMIT. Отдельный отбор по модели позволяет использовать индекс
// catalog_products_model_key до соединения с таблицами видимости.
const selectAlternatives = `WITH model_offers AS MATERIALIZED (
        SELECT p.tenant_id, p.product_id, p.price, p.available, p.projected_at, p.on_sale
        FROM catalog_products p
        WHERE p.model_key = $1 AND p.tenant_id <> $2
    ), candidates AS (
        SELECT p.tenant_id, p.product_id, p.price,
            CASE WHEN stock.stock_at > p.projected_at THEN stock.available ELSE p.available END > 0 AS in_stock
        FROM model_offers p
        ` + visibleOfferJoinsSQL + `
        LEFT JOIN offers stock ON stock.tenant_id = p.tenant_id AND stock.product_id = p.product_id
        WHERE ` + visibleOfferSQL + `
    ), ranked AS (
        SELECT tenant_id, product_id, price, in_stock,
            row_number() OVER (
                PARTITION BY tenant_id ORDER BY in_stock DESC, price, product_id COLLATE "C"
            ) AS position,
            count(*) OVER (PARTITION BY tenant_id) AS offer_count
        FROM candidates
    ), shops AS (
        SELECT tenant_id, offer_count, count(*) OVER () AS shop_count
        FROM ranked
        WHERE position = 1
        ORDER BY in_stock DESC, price, tenant_id COLLATE "C"
        LIMIT $3
    )
    SELECT ranked.tenant_id, ranked.product_id, shops.shop_count,
        shops.shop_count > $3 OR shops.offer_count > $4 AS truncated
    FROM shops JOIN ranked USING (tenant_id)
    WHERE ranked.position <= $4
    LIMIT ($3 * $4)`

// OfferAlternatives читает видимые предложения модели у других магазинов.
type OfferAlternatives struct {
	source *connectionSource
}

// NewOfferAlternatives подключает отбор предложений к пулу чтения.
func NewOfferAlternatives(pool *ClassPool) *OfferAlternatives {
	return &OfferAlternatives{source: newConnectionSource(pool)}
}

// SelectAlternatives выбирает варианты по тем же условиям видимости, что CountSellers.
func (s *OfferAlternatives) SelectAlternatives(
	ctx context.Context, modelKey string, exclude ids.TenantID,
) (ports.AlternativeSelection, error) {
	var selection ports.AlternativeSelection
	err := s.source.withConnection(ctx, func(ctx context.Context, db *gorm.DB) error {
		rows, err := rawSQL(
			ctx,
			db,
			selectAlternatives,
			modelKey,
			exclude,
			ports.MaxAlternativeShops,
			ports.MaxOffersPerAlternativeShop,
		).Rows()
		if err != nil {
			return err
		}
		defer func() {
			_ = rows.Close()
		}()
		for rows.Next() {
			var id ids.OfferID
			var truncated bool
			if err := rows.Scan(&id.Tenant, &id.Product, &selection.Total, &truncated); err != nil {
				return err
			}
			selection.IDs = append(selection.IDs, id)
			selection.Truncated = selection.Truncated || truncated
		}
		return rows.Err()
	})
	return selection, err
}
