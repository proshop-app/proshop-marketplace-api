package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

const (
	countBuyerFavorites   = `SELECT count(*) FROM buyer_favorites WHERE buyer_id = $1`
	getBuyerFavoritesPage = `SELECT snapshot FROM buyer_favorites
  WHERE buyer_id = $1 ORDER BY created_at DESC, tenant_id, product_id LIMIT $2 OFFSET $3`
	countBuyerPriceDrops = `SELECT count(*) FROM buyer_price_watches w
  JOIN catalog_products p ON w.tenant_id = p.tenant_id AND w.product_id = p.product_id
  JOIN participants pa ON pa.tenant_id = p.tenant_id
  JOIN tenants t ON t.tenant_id = p.tenant_id
  JOIN moderation_verdicts mv ON mv.tenant_id = p.tenant_id AND mv.product_id = p.product_id
  WHERE w.buyer_id = $1 AND NOT p.deleted AND pa.enabled AND pa.delivery_valid AND t.status = 'active'
  AND mv.status = 'allowed' AND COALESCE((p.card->>'visible')::boolean, false)
  AND COALESCE((p.card->'publication'->>'published')::boolean, false)
  AND p.price < w.price_at_watch
  AND (w.target_price IS NULL OR p.price <= w.target_price)`
	putBuyerFavorite = `INSERT INTO buyer_favorites(buyer_id, tenant_id, product_id, snapshot)
  VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`

	lockBuyerProfile    = `SELECT pg_advisory_xact_lock(hashtextextended($1, 39))`
	tryLockBuyerProfile = `SELECT pg_try_advisory_xact_lock(hashtextextended($1, 39))`
	tryLockBuyerLists   = `SELECT pg_try_advisory_xact_lock(hashtextextended($1, 40))`
	getBuyerProfile     = `SELECT body, version FROM buyer_profiles WHERE buyer_id = $1`
	insertBuyerProfile  = `INSERT INTO buyer_profiles(buyer_id, body, version) VALUES ($1, $2, $3)
  ON CONFLICT DO NOTHING`
	updateBuyerProfile = `UPDATE buyer_profiles
  SET body = $2,
  version = $3
  WHERE buyer_id = $1 AND version = $4`
	getBuyerSaved = `SELECT snapshot, price_at_watch, target_price FROM buyer_price_watches
  WHERE buyer_id = $1 ORDER BY created_at DESC, tenant_id, product_id`
	putBuyerSaved = `INSERT INTO buyer_price_watches(
  buyer_id, tenant_id, product_id, snapshot, price_at_watch, target_price)
  VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT(buyer_id, tenant_id, product_id) DO UPDATE
  SET target_price = EXCLUDED.target_price`
	deleteBuyerSaved      = `DELETE FROM buyer_price_watches WHERE buyer_id = $1 AND tenant_id = $2 AND product_id = $3`
	getBuyerSubscriptions = `SELECT tenant_id FROM buyer_shop_subscriptions WHERE buyer_id = $1
  ORDER BY created_at DESC, tenant_id`
	putBuyerSubscription = `INSERT INTO buyer_shop_subscriptions(buyer_id, tenant_id)
  VALUES ($1, $2) ON CONFLICT DO NOTHING`
	deleteBuyerSubscription = `DELETE FROM buyer_shop_subscriptions WHERE buyer_id = $1 AND tenant_id = $2`
	getShopSubscribers      = `SELECT count(*) FROM buyer_shop_subscriptions WHERE tenant_id = $1`
	isShopSubscriber        = `SELECT EXISTS(SELECT 1 FROM buyer_shop_subscriptions
  WHERE tenant_id = $1 AND buyer_id = $2)`
	deleteBuyerFavorite = `DELETE FROM buyer_favorites WHERE buyer_id = $1 AND tenant_id = $2 AND product_id = $3`
	favoriteStats       = `SELECT count(*), EXISTS(SELECT 1 FROM buyer_favorites
  WHERE buyer_id = $1 AND tenant_id = $2 AND product_id = $3) FROM buyer_favorites WHERE buyer_id = $1`
	watchStats = `SELECT count(*), EXISTS(SELECT 1 FROM buyer_price_watches
  WHERE buyer_id = $1 AND tenant_id = $2 AND product_id = $3) FROM buyer_price_watches WHERE buyer_id = $1`
	updateWatchTarget = `UPDATE buyer_price_watches SET target_price = $4
  WHERE buyer_id = $1 AND tenant_id = $2 AND product_id = $3`
)

// BuyerFeatures — транзакционное хранилище покупательских данных.
type BuyerFeatures struct {
	connection *core.Connection
}

// Lock сериализует сохранение ПВЗ в профиле при оформлении заказа.
func (r *BuyerFeatures) Lock(ctx context.Context, id ids.UUID) error {
	_, err := r.connection.ExecNative(ctx, lockBuyerProfile, string(id))
	return err
}

// TryLockProfile согласует запись профиля с сохранением ПВЗ при оформлении.
func (r *BuyerFeatures) TryLockProfile(ctx context.Context, id ids.UUID) error {
	return r.tryLock(ctx, id, tryLockBuyerProfile)
}

// TryLockLists сохраняет лимиты списков при параллельной записи с разных реплик.
func (r *BuyerFeatures) TryLockLists(ctx context.Context, id ids.UUID) error {
	return r.tryLock(ctx, id, tryLockBuyerLists)
}

func (r *BuyerFeatures) tryLock(ctx context.Context, id ids.UUID, query string) error {
	var acquired bool
	if err := r.connection.ScanNative(ctx, query, []any{string(id)}, &acquired); err != nil {
		return err
	}
	if !acquired {
		return buyer.ErrFeaturesBusy
	}
	return nil
}

// Profile возвращает пустой профиль до первого сохранения.
func (r *BuyerFeatures) Profile(ctx context.Context, id ids.UUID) (*buyer.Profile, error) {
	var raw []byte
	var state buyer.ProfileState
	err := r.connection.ScanNative(ctx, getBuyerProfile, []any{string(id)}, &raw, &state.Version)
	if core.NotFound(err) {
		return buyer.RestoreProfile(state), nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, errBuyerData.Wrap(err)
	}
	return buyer.RestoreProfile(state), nil
}

// SaveProfile — сохраняет профиль только при совпадении исходной версии.
func (r *BuyerFeatures) SaveProfile(ctx context.Context, id ids.UUID, profile *buyer.Profile) error {
	state := profile.State()
	raw, err := json.Marshal(state)
	if err != nil {
		return errBuyerData.Wrap(err)
	}
	query := updateBuyerProfile
	args := []any{string(id), raw, state.Version, profile.OriginVersion()}
	if profile.OriginVersion() == 0 {
		query = insertBuyerProfile
		args = args[:3]
	}
	affected, err := r.connection.ExecNative(ctx, query, args...)
	if err != nil {
		return err
	}
	if affected != 1 {
		return buyer.ErrProfileConflict
	}
	profile.MarkSaved()
	return nil
}

// Saved — читает наблюдения покупателя.
func (r *BuyerFeatures) Saved(ctx context.Context, id ids.UUID) ([]ports.SavedOffer, error) {
	var result []ports.SavedOffer
	err := r.readRows(ctx, getBuyerSaved, []any{string(id)}, func(rows pgx.Rows) error {
		items := []ports.SavedOffer{}
		for rows.Next() {
			item, err := readSavedOffer(rows)
			if err != nil {
				return err
			}
			items = append(items, item)
		}
		result = items
		return nil
	})
	return result, err
}

func readSavedOffer(rows pgx.Rows) (ports.SavedOffer, error) {
	var item ports.SavedOffer
	var raw []byte
	var initial int64
	var target *int64
	if err := rows.Scan(&raw, &initial, &target); err != nil {
		return item, err
	}
	if err := json.Unmarshal(raw, &item.Offer); err != nil {
		return item, errBuyerData.Wrap(err)
	}
	item.PriceAtWatch = money.FromKopecks(initial)
	if target != nil {
		value := money.FromKopecks(*target)
		item.TargetPrice = &value
	}
	return item, nil
}

// PutSaved — добавляет предложение или меняет цель без сброса исходной цены.
func (r *BuyerFeatures) PutSaved(
	ctx context.Context,
	id ids.UUID,
	kind ports.SavedKind,
	item ports.SavedOffer,
) error {
	key, err := ids.ParseOfferID(item.Offer.ID)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(item.Offer)
	if err != nil {
		return errBuyerData.Wrap(err)
	}
	tenant, product := string(key.Tenant), string(key.Product)
	if kind == ports.Favorites {
		_, err := r.connection.ExecNative(ctx, putBuyerFavorite, string(id), tenant, product, raw)
		return err
	}
	var target *int64
	if item.TargetPrice != nil {
		value := item.TargetPrice.Kopecks()
		target = &value
	}
	_, err = r.connection.ExecNative(
		ctx,
		putBuyerSaved,
		string(id),
		tenant,
		product,
		raw,
		item.PriceAtWatch.Kopecks(),
		target,
	)
	return err
}

// DeleteSaved — идемпотентно удаляет предложение из списка.
func (r *BuyerFeatures) DeleteSaved(ctx context.Context, id ids.UUID, kind ports.SavedKind, offer string) error {
	key, err := ids.ParseOfferID(offer)
	if err != nil {
		return err
	}
	query := deleteBuyerSaved
	if kind == ports.Favorites {
		query = deleteBuyerFavorite
	}
	_, err = r.connection.ExecNative(ctx, query, string(id), string(key.Tenant), string(key.Product))
	return err
}

// Subscriptions — возвращает подписки покупателя.
func (r *BuyerFeatures) Subscriptions(ctx context.Context, id ids.UUID) ([]ids.TenantID, error) {
	var result []ids.TenantID
	err := r.readRows(ctx, getBuyerSubscriptions, []any{string(id)}, func(rows pgx.Rows) error {
		items := []ids.TenantID{}
		for rows.Next() {
			var tenant ids.TenantID
			if err := rows.Scan(&tenant); err != nil {
				return err
			}
			items = append(items, tenant)
		}
		result = items
		return nil
	})
	return result, err
}

// Subscribe — идемпотентно меняет подписку под блокировкой покупателя.
func (r *BuyerFeatures) Subscribe(
	ctx context.Context,
	id ids.UUID,
	tenant ids.TenantID,
	enabled ports.SubscriptionState,
) error {
	query := putBuyerSubscription
	if !enabled {
		query = deleteBuyerSubscription
	}
	_, err := r.connection.ExecNative(ctx, query, string(id), string(tenant))
	return err
}

// Subscribers — вычисляет число подписчиков и признак текущего покупателя.
func (r *BuyerFeatures) Subscribers(ctx context.Context, tenant ids.TenantID, id ids.UUID) (int, bool, error) {
	var count int
	var subscribed bool
	err := r.connection.ScanNative(ctx, getShopSubscribers, []any{string(tenant)}, &count)
	if err == nil && id != "" {
		err = r.connection.ScanNative(ctx, isShopSubscriber, []any{string(tenant), string(id)}, &subscribed)
	}
	return count, subscribed, err
}

// FavoritesPage не читает снимки за пределами страницы.
func (r *BuyerFeatures) FavoritesPage(
	ctx context.Context,
	id ids.UUID,
	limit, offset int,
) ([]ports.SavedOffer, int, error) {
	var total int
	if err := r.connection.ScanNative(ctx, countBuyerFavorites, []any{string(id)}, &total); err != nil {
		return nil, 0, err
	}
	var result []ports.SavedOffer
	err := r.readRows(ctx, getBuyerFavoritesPage, []any{string(id), limit, offset}, func(rows pgx.Rows) error {
		items := []ports.SavedOffer{}
		for rows.Next() {
			var raw []byte
			var item ports.SavedOffer
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &item.Offer); err != nil {
				return errBuyerData.Wrap(err)
			}
			items = append(items, item)
		}
		result = items
		return nil
	})
	if result == nil {
		return nil, 0, err
	}
	return result, total, err
}

func (r *BuyerFeatures) readRows(
	ctx context.Context,
	query string,
	args []any,
	consume func(pgx.Rows) error,
) error {
	return r.connection.WithNativeTransaction(ctx, func(ctx context.Context, conn *pgx.Conn) (err error) {
		rows, err := conn.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer func() {
			rows.Close()
			if cause := rows.Err(); cause != nil && !errors.Is(err, cause) {
				if err != nil {
					err = errors.Join(err, cause)
				} else {
					err = cause
				}
			}
		}()
		return consume(rows)
	})
}

// PriceDrops считает действующие цены без чтения сохранённых карточек.
func (r *BuyerFeatures) PriceDrops(ctx context.Context, id ids.UUID) (int, error) {
	var count int
	err := r.connection.ScanNative(ctx, countBuyerPriceDrops, []any{string(id)}, &count)
	return count, err
}

// SavedStats проверяет лимит и наличие без чтения снимков.
func (r *BuyerFeatures) SavedStats(
	ctx context.Context,
	id ids.UUID,
	kind ports.SavedKind,
	offer ids.OfferID,
) (int, bool, error) {
	query := favoriteStats
	if kind == ports.PriceWatches {
		query = watchStats
	}
	var count int
	var exists bool
	err := r.connection.ScanNative(
		ctx,
		query,
		[]any{string(id), string(offer.Tenant), string(offer.Product)},
		&count,
		&exists,
	)
	return count, exists, err
}

// UpdateTarget сохраняет исходную цену и снимок существующей записи.
func (r *BuyerFeatures) UpdateTarget(
	ctx context.Context,
	id ids.UUID,
	kind ports.SavedKind,
	offer ids.OfferID,
	target *money.Money,
) error {
	if kind == ports.Favorites {
		return nil
	}
	var price *int64
	if target != nil {
		value := target.Kopecks()
		price = &value
	}
	_, err := r.connection.ExecNative(
		ctx,
		updateWatchTarget,
		string(id),
		string(offer.Tenant),
		string(offer.Product),
		price,
	)
	return err
}
