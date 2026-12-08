// Package storecache кэширует публичные списки карточек, не сохраняя персональные ответы.
package storecache

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const cardCacheTTL = 20 * time.Minute

// UnitOfWork сохраняет транзакции источника; Redis используется только для публичного чтения.
type UnitOfWork struct {
	source  ports.UnitOfWork
	cache   ports.StoreCardCache
	flights singleflight.Group
}

type scope struct {
	ports.Tx
	owner *UnitOfWork
}

type cards struct {
	ports.StoreCards
	owner *UnitOfWork
}

// NewUnitOfWork оборачивает только публичные List и BatchPublic; остальные порты не меняются.
func NewUnitOfWork(source ports.UnitOfWork, cache ports.StoreCardCache) *UnitOfWork {
	return &UnitOfWork{source: source, cache: cache}
}

// Do сохраняет исходные commit/rollback и оборачивает только чтение карточек.
func (u *UnitOfWork) Do(ctx context.Context, fn func(context.Context, ports.Tx) error) error {
	return u.source.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return fn(ctx, scope{Tx: tx, owner: u})
	})
}

func (s scope) StoreCards() ports.StoreCards {
	return cards{StoreCards: s.Tx.StoreCards(), owner: s.owner}
}

func (r cards) List(ctx context.Context, category string, limit, offset int) (ports.ShopPage, error) {
	// Продажи меняют общий порядок часто: читаем страницу по индексу PostgreSQL
	// без общей инвалидации Redis на каждое складское событие.
	if category == "" {
		return r.StoreCards.List(ctx, category, limit, offset)
	}
	valid := func(page ports.ShopPage) bool {
		return page.Items != nil && page.Limit == limit && page.Offset == offset &&
			page.Total >= len(page.Items) && validCards(page.Items)
	}
	source := func() (ports.ShopPage, error) {
		return r.StoreCards.List(ctx, category, limit, offset)
	}
	return readCards(ctx, r, "list", []any{category, limit, offset}, nil, valid, source, clonePage)
}

func (r cards) BatchPublic(ctx context.Context, tenants []ids.TenantID) ([]ports.ShopCard, error) {
	if len(tenants) == 0 {
		return []ports.ShopCard{}, nil
	}
	valid := func(items []ports.ShopCard) bool {
		return items != nil && validCards(items)
	}
	source := func() ([]ports.ShopCard, error) {
		return r.StoreCards.BatchPublic(ctx, tenants)
	}
	return readCards(ctx, r, "batch", tenants, tenants, valid, source, cloneCards)
}

func readCards[T any](
	ctx context.Context,
	r cards,
	kind string,
	args any,
	tenants []ids.TenantID,
	valid func(T) bool,
	source func() (T, error),
	clone func(T) T,
) (T, error) {
	var zero T
	version, err := r.CacheVersion(ctx, tenants...)
	if err != nil {
		slog.WarnContext(ctx, "Не удалось прочитать поколение кэша карточек", "kind", kind, "err", err)
		value, _, err := loadCards(source)
		return value, err
	}
	encoded, err := json.Marshal(args)
	if err != nil {
		return zero, err
	}
	key := fmt.Sprintf("v3:%d:%s:%x", version, kind, sha256.Sum256(encoded))
	if value, hit, err := cachedCards(ctx, r.owner.cache, key, kind, valid); hit {
		return value, nil
	} else if err != nil {
		value, _, err := loadCards(source)
		return value, err
	}

	result, err, shared := r.owner.flights.Do(key, func() (any, error) {
		return fillCardCache(ctx, r.owner.cache, key, kind, valid, source)
	})
	if ctx.Err() != nil {
		return zero, ctx.Err()
	}
	if err != nil {
		// Отмена первого запроса не должна отменять независимых ожидающих читателей.
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			value, _, err := loadCards(source)
			return value, err
		}
		return zero, err
	}
	value := result.(T)
	if shared {
		// Как и при чтении из Redis, у каждого потребителя свой снимок.
		value = clone(value)
	}
	return value, nil
}

func fillCardCache[T any](
	ctx context.Context,
	cache ports.StoreCardCache,
	key, kind string,
	valid func(T) bool,
	source func() (T, error),
) (T, error) {
	value, hit, readErr := cachedCards(ctx, cache, key, kind, valid)
	if hit {
		return value, nil
	}
	value, raw, err := loadCards(source)
	if err != nil || readErr != nil {
		return value, err
	}
	// Старый запрос пишет только в своё поколение: следующий GET уже выберет новый ключ.
	if err := cache.Set(ctx, key, raw, cardCacheTTL); err != nil {
		slog.WarnContext(ctx, "Не удалось записать кэш карточек", "kind", kind, "err", err)
	}
	return value, nil
}

func cachedCards[T any](
	ctx context.Context,
	cache ports.StoreCardCache,
	key, kind string,
	valid func(T) bool,
) (T, bool, error) {
	var zero T
	raw, hit, err := cache.Get(ctx, key)
	if err != nil {
		slog.WarnContext(ctx, "Не удалось прочитать кэш карточек", "kind", kind, "err", err)
		return zero, false, err
	}
	if !hit {
		return zero, false, nil
	}
	value, err := decodeCards(raw, valid)
	if err != nil {
		slog.WarnContext(ctx, "Повреждён кэш карточек", "kind", kind, "err", err)
		return zero, false, nil
	}
	return value, true, nil
}

func loadCards[T any](source func() (T, error)) (T, []byte, error) {
	var zero T
	value, err := source()
	if err != nil {
		return zero, nil, err
	}
	// Ошибка кодирования остаётся ошибкой чтения и при обходе Redis.
	raw, err := json.Marshal(value)
	if err != nil {
		return zero, nil, err
	}
	return value, raw, nil
}
