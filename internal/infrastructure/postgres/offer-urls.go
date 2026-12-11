package postgres

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	lru "github.com/hashicorp/golang-lru/v2"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	offerURLMissTTL   = 2 * time.Second
	offerURLMissLimit = 4096

	offerURLProduct = `
        SELECT h.product_id, h.tenant_id
        FROM participants pa
        JOIN catalog_offer_url_history h ON h.tenant_id = pa.tenant_id AND h.url = $2
        WHERE pa.slug = $1`
)

// OfferURLs читает только историю адресов.
type OfferURLs struct {
	pool   *pgxpool.Pool
	clock  ports.Clock
	misses *lru.Cache[[sha256.Size]byte, time.Time]
}

// NewOfferURLs использует пул публичных чтений.
func NewOfferURLs(pool *ClassPool, clock ports.Clock) *OfferURLs {
	misses, _ := lru.New[[sha256.Size]byte, time.Time](offerURLMissLimit)
	return &OfferURLs{
		pool:   pool.pool,
		clock:  clock,
		misses: misses,
	}
}

// ByURL разрешает прежний адрес в ключ для чтения карточки в поиске.
func (r *OfferURLs) ByURL(ctx context.Context, slug, url string) (ids.OfferID, error) {
	key := sha256.Sum256([]byte(slug + "\x00" + url))
	now := r.clock.Now()
	if expires, ok := r.misses.Get(key); ok && now.Before(expires) {
		return ids.OfferID{}, catalog.ErrOfferNotFound
	}

	var id ids.OfferID
	err := r.pool.QueryRow(ctx, offerURLProduct, slug, url).Scan(&id.Product, &id.Tenant)
	if notFound(err) {
		r.misses.Add(key, now.Add(offerURLMissTTL))
		return ids.OfferID{}, catalog.ErrOfferNotFound
	}
	if err != nil {
		return ids.OfferID{}, ErrUnavailable.Wrap(fmt.Errorf("адрес предложения: %w", err))
	}
	return id, nil
}
