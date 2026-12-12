package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const offerURLProduct = `
        SELECT h.product_id, h.tenant_id
        FROM participants pa
        JOIN catalog_offer_url_history h ON h.tenant_id = pa.tenant_id AND h.url = $2
        WHERE pa.slug = $1`

// OfferURLs читает только историю адресов.
type OfferURLs struct {
	pool *pgxpool.Pool
}

// NewOfferURLs использует пул публичных чтений.
func NewOfferURLs(pool *core.ClassPool) *OfferURLs {
	return &OfferURLs{pool: pool.Native()}
}

// ByURL разрешает прежний адрес в ключ для чтения карточки в поиске.
func (r *OfferURLs) ByURL(ctx context.Context, slug, url string) (ids.OfferID, error) {
	var id ids.OfferID
	err := r.pool.QueryRow(ctx, offerURLProduct, slug, url).Scan(&id.Product, &id.Tenant)
	if core.NotFound(err) {
		return ids.OfferID{}, catalog.ErrOfferNotFound
	}
	if err != nil {
		return ids.OfferID{}, core.ErrUnavailable.Wrap(fmt.Errorf("адрес предложения: %w", err))
	}
	return id, nil
}
