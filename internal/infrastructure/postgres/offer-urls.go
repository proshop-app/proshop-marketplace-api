package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	offerURLProduct = `
        SELECT COALESCE(
            (SELECT p.product_id FROM catalog_products p
             WHERE p.tenant_id = pa.tenant_id AND NOT p.deleted AND lower(p.card->>'url') = lower($2)),
            (SELECT h.product_id FROM catalog_offer_url_history h
             JOIN catalog_products p USING (tenant_id, product_id)
             WHERE h.tenant_id = pa.tenant_id AND h.url = lower($2) AND NOT p.deleted)
        ), pa.tenant_id
        FROM participants pa
        WHERE pa.slug = $1`
)

// OfferURLs читает адрес из проекции; ответ покупателю собирает поиск.
type OfferURLs struct{ pool *pgxpool.Pool }

// NewOfferURLs использует пул публичных чтений.
func NewOfferURLs(pool *ClassPool) *OfferURLs { return &OfferURLs{pool: pool.pool} }

// ByURL разрешает текущий адрес первым, историю читает только при промахе.
func (r *OfferURLs) ByURL(ctx context.Context, slug, url string) (ids.OfferID, error) {
	var id ids.OfferID
	var product *string
	err := r.pool.QueryRow(ctx, offerURLProduct, slug, url).Scan(&product, &id.Tenant)
	if notFound(err) || (err == nil && product == nil) {
		return ids.OfferID{}, catalog.ErrOfferNotFound
	}
	if err != nil {
		return ids.OfferID{}, ErrUnavailable.Wrap(fmt.Errorf("адрес предложения: %w", err))
	}
	id.Product = ids.ProductID(*product)
	return id, nil
}
