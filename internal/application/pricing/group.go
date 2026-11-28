// Package pricing получает снимок цены и скидок через порт магазина.
package pricing

import (
	"context"
	"sync"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

// Ограничение защищает сервер от всплеска запросов корзины с множеством магазинов.
const pricingConcurrency = 8

// ErrSellerUnreachable — магазин не ответил на перепроверку.
var ErrSellerUnreachable = errs.New(errs.Unavailable, "cart.seller_unreachable", "магазин не ответил, попробуйте позже")

// PriceGroups получает единый снимок цены и скидок вне транзакции.
func PriceGroups(
	ctx context.Context,
	platform ports.GroupPriceReader,
	groups []cart.Group,
) (map[ids.TenantID]ports.GroupPricing, error) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	var failed error
	results := make(map[ids.TenantID]ports.GroupPricing, len(groups))
	limit := make(chan struct{}, pricingConcurrency)
	for _, group := range groups {
		wg.Add(1)
		var result ports.GroupPricing
		safego.Run(
			"cart.price-group",
			func() error {
				var err error
				result, err = priceGroup(ctx, platform, group, limit)
				return err
			},
			func(err error) {
				defer wg.Done()
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					message := "магазин " + string(group.TenantID) + " не ответил, попробуйте позже"
					failed = ErrSellerUnreachable.WithMessage(message).Wrap(err)
					return
				}
				results[group.TenantID] = result
			},
		)
	}
	wg.Wait()
	return results, failed
}

// priceGroup спрашивает цену группы, заняв место из общего предела одновременных вызовов.
func priceGroup(
	ctx context.Context,
	platform ports.GroupPriceReader,
	group cart.Group,
	limit chan struct{},
) (ports.GroupPricing, error) {
	select {
	case limit <- struct{}{}:
	case <-ctx.Done():
		return ports.GroupPricing{}, ctx.Err()
	}
	defer func() { <-limit }()
	request := ports.GroupPricingRequest{}
	if group.PromoCode != nil {
		request.PromoCode = group.PromoCode.Code
	}
	for _, line := range group.Lines {
		request.Items = append(request.Items, ports.ItemRequest{
			ProductID: line.Offer.Product,
			Quantity:  line.Quantity,
		})
	}
	return platform.PriceGroup(ports.WithPlatformCallClass(ctx, ports.PlatformCheckout), group.TenantID, request)
}
