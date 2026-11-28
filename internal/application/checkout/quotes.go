package checkout

import (
	"context"
	"slices"
	"sync"

	"github.com/proshop-app/proshop-marketplace/internal/application/pricing"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

func (s *Service) quote(
	ctx context.Context,
	groups []checkout.Group,
	selection checkout.Selection,
) map[ids.TenantID]delivery.Quote {
	fresh := slices.Clone(groups)
	for i := range fresh {
		if !fresh[i].Abandoned && fresh[i].OrderID == "" {
			fresh[i].Quote = nil
		}
	}
	return s.quoteSelections(ctx, fresh, func(checkout.Group) *checkout.Selection { return &selection })
}

func (s *Service) quoteSelections(
	ctx context.Context,
	groups []checkout.Group,
	selection func(checkout.Group) *checkout.Selection,
) map[ids.TenantID]delivery.Quote {
	var mu sync.Mutex
	var wg sync.WaitGroup
	quotes := make(map[ids.TenantID]delivery.Quote, len(groups))
	for _, group := range groups {
		if group.Excluded() || group.OrderID != "" {
			if group.Quote != nil {
				mu.Lock()
				quotes[group.TenantID] = *group.Quote
				mu.Unlock()
			}
			continue
		}
		selected := selection(group)
		if selected == nil {
			mu.Lock()
			quotes[group.TenantID] = delivery.Quote{
				Status:    delivery.QuoteUnavailable,
				Reason:    delivery.ReasonCarrierNotConnected,
				ExpiresAt: s.clock.Now().Add(s.config.QuoteTTL),
			}
			mu.Unlock()
			continue
		}
		wg.Add(1)
		var quote delivery.Quote
		safego.Run(
			"checkout.quote",
			func() error {
				quote = s.quoteGroup(ctx, group, *selected)
				return nil
			},
			func(err error) {
				defer wg.Done()
				// Паника расчёта одного магазина — магазин недоступен, а не зависшая покупка.
				if err != nil {
					quote = delivery.Unreachable(s.clock.Now())
				}
				mu.Lock()
				quotes[group.TenantID] = quote
				mu.Unlock()
			},
		)
	}
	wg.Wait()
	return quotes
}

func (s *Service) quoteGroup(
	ctx context.Context,
	group checkout.Group,
	selection checkout.Selection,
) delivery.Quote {
	if group.Carriers != nil && !slices.Contains(group.Regions, selection.RegionCode) {
		return delivery.Quote{
			Status:    delivery.QuoteUnavailable,
			Reason:    delivery.ReasonRegionNotAllowed,
			ExpiresAt: s.clock.Now().Add(s.config.QuoteTTL),
		}
	}

	// Бюджет — данными: срок расчёту ставит ограждение и засчитывает зависание магазину.
	callCtx := ports.WithPlatformCallBudget(ctx, s.config.QuoteTimeout)
	items := make([]ports.ItemRequest, 0, len(group.Lines))
	for _, line := range group.Lines {
		items = append(items, ports.ItemRequest{ProductID: line.Offer.Product, Quantity: line.Quantity})
	}

	var review *ports.DispatchReview
	if group.Status == checkout.GroupDeliveryRequoted && group.DispatchReviewRevision > 0 {
		review = &ports.DispatchReview{
			ExternalCheckoutID: group.ExternalCheckoutID,
			GroupID:            group.TenantID,
			Revision:           group.DispatchReviewRevision,
		}
	}
	offered, err := s.platform.QuoteDelivery(
		callCtx,
		group.TenantID,
		ports.QuoteRequest{
			DispatchReview:  review,
			Carrier:         selection.Carrier,
			PickupPointCode: selection.PickupPointCode,
			City:            selection.City,
			Items:           items,
		},
	)
	now := s.clock.Now()
	if err != nil {
		return delivery.Unreachable(now)
	}

	quote, err := delivery.NewQuote(offered, now, s.config.QuoteTTL)
	if err != nil {
		return delivery.Unreachable(now)
	}

	return quote
}

// deliverySettings читает службы и регионы магазинов одним запросом проекции.
func (s *Service) deliverySettings(
	ctx context.Context,
	groups []checkout.Group,
) (map[ids.TenantID]participant.State, error) {
	settings := make(map[ids.TenantID]participant.State, len(groups))
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		keys := make([]ids.TenantID, len(groups))
		for i, group := range groups {
			keys[i] = group.TenantID
		}
		participants, err := tx.Participants().Batch(ctx, keys)
		if err != nil {
			return err
		}
		for tenant, p := range participants {
			settings[tenant] = p.State()
		}

		return nil
	})

	return settings, err
}

// check спрашивает у магазинов цену и наличие позиций покупки.
func (s *Service) check(
	ctx context.Context,
	groups []checkout.Group,
) (map[ids.OfferID]checkout.PriceCheck, error) {
	cartGroups := make([]cart.Group, 0, len(groups))
	checks := make(map[ids.OfferID]checkout.PriceCheck)

	for _, group := range groups {
		if group.Excluded() || group.Status != "" {
			for _, line := range group.Lines {
				checks[line.Offer] = checkout.PriceCheck{
					Exists:    true,
					Price:     line.Price,
					Available: line.Quantity,
					Discounts: line.Discounts,
				}
			}
			continue
		}

		cartGroup := cart.Group{TenantID: group.TenantID}
		if group.PromoCode != "" {
			cartGroup.PromoCode = &cart.PromoCode{Code: group.PromoCode}
		}
		for _, line := range group.Lines {
			cartGroup.Lines = append(
				cartGroup.Lines,
				cart.Line{Offer: line.Offer, Quantity: line.Quantity, Price: line.Price},
			)
		}

		cartGroups = append(cartGroups, cartGroup)
	}

	results, err := pricing.PriceGroups(ctx, s.platform, cartGroups)
	if err != nil {
		return nil, err
	}
	for tenant, result := range results {
		if result.PromoCode != nil && !result.PromoCode.Valid {
			if result.PromoCode.Message != nil {
				return nil, checkout.ErrPromoInvalid.WithMessage(*result.PromoCode.Message)
			}
			return nil, checkout.ErrPromoInvalid
		}
		for _, item := range result.Items {
			checks[ids.OfferID{Tenant: tenant, Product: item.ProductID}] = checkout.PriceCheck{
				Exists:    item.Exists,
				Price:     item.Price,
				Available: item.Available,
				Discounts: result.Discounts[item.ProductID],
			}
		}
	}

	return checks, nil
}
