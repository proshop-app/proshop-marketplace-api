package checkout

import (
	"context"
	"errors"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type cartSnapshot struct {
	lines  []checkout.Line
	codes  map[ids.TenantID]string
	issues map[ids.OfferID]cart.Issue
}

// Create собирает покупку из корзины. Повтор с тем же ключом отдаёт ту же покупку.
func (s *Service) Create(ctx context.Context, buyerID ids.UUID, rawKey string) (checkout.State, error) {
	key, err := checkout.ParseIdempotencyKey(rawKey)
	if err != nil {
		return checkout.State{}, err
	}

	if existing, err := s.byKey(ctx, buyerID, key); err == nil || !errors.Is(err, checkout.ErrNotFound) {
		return existing, err
	}

	snapshot, err := s.readCartSnapshot(ctx, buyerID)
	if err != nil {
		return checkout.State{}, err
	}
	created, err := s.prepareCheckout(ctx, buyerID, key, snapshot)
	if err != nil {
		return checkout.State{}, err
	}
	checks, err := s.check(ctx, created.Groups())
	if err != nil {
		return checkout.State{}, s.verifyOnPromoError(ctx, buyerID, err)
	}
	changed, err := created.Reprice(checks, s.clock.Now())
	if err != nil {
		if errors.Is(err, checkout.ErrOfferUnavailable) {
			s.verifyCart(ctx, buyerID)
		}
		return checkout.State{}, err
	}
	if changed {
		s.verifyCart(ctx, buyerID)
		return checkout.State{}, checkout.ErrChanged
	}
	err = s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return tx.Checkouts().Add(ctx, created)
	})
	if errors.Is(err, checkout.ErrDuplicateKey) {
		return s.byKey(ctx, buyerID, key)
	}
	if err != nil {
		return checkout.State{}, err
	}

	return created.State(), nil
}

func (s *Service) readCartSnapshot(ctx context.Context, buyerID ids.UUID) (cartSnapshot, error) {
	snapshot := cartSnapshot{
		codes:  make(map[ids.TenantID]string),
		issues: make(map[ids.OfferID]cart.Issue),
	}

	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		c, err := tx.Carts().ByBuyer(ctx, buyerID)
		if errors.Is(err, cart.ErrNotFound) {
			return checkout.ErrEmpty
		}
		if err != nil {
			return err
		}
		if c.Expired(s.clock.Now()) {
			return checkout.ErrEmpty
		}

		for tenant, promo := range c.State().Promos {
			if promo.Valid || promo.Message == nil {
				snapshot.codes[tenant] = promo.Code
			}
		}
		for _, line := range c.Lines() {
			snapshot.issues[line.Offer] = line.Issue

			snapshot.lines = append(
				snapshot.lines,
				checkout.Line{
					Offer:     line.Offer,
					Name:      line.Name,
					URL:       line.URL,
					Quantity:  line.Quantity,
					Price:     line.Price,
					Discounts: line.Discounts,
				},
			)
		}

		return nil
	})
	return snapshot, err
}

func (s *Service) prepareCheckout(
	ctx context.Context,
	buyerID ids.UUID,
	key string,
	snapshot cartSnapshot,
) (*checkout.Checkout, error) {
	created, err := checkout.New(s.ids.NewUUID(), buyerID, key, snapshot.lines, s.clock.Now())
	if err != nil {
		return nil, err
	}

	settings, err := s.deliverySettings(ctx, created.Groups())
	if err != nil {
		return nil, err
	}
	eligible := make([]checkout.Line, 0, len(snapshot.lines))
	for _, line := range snapshot.lines {
		setting, found := settings[line.Offer.Tenant]
		if !found || !participant.Restore(setting).DeliveryValid() || !setting.Enabled {
			continue
		}
		issue := snapshot.issues[line.Offer]
		if issue == cart.IssueUnavailable || issue == cart.IssueNotEnoughStock {
			return nil, checkout.ErrOfferUnavailable
		}
		eligible = append(eligible, line)
	}
	if len(eligible) == 0 {
		return nil, checkout.ErrOfferUnavailable
	}
	created, err = checkout.New(created.ID(), buyerID, key, eligible, s.clock.Now())
	if err != nil {
		return nil, err
	}
	options := make(map[ids.TenantID][]string, len(settings))
	regions := make(map[ids.TenantID][]string, len(settings))
	for tenant, setting := range settings {
		options[tenant] = setting.Delivery.Carriers
		regions[tenant] = setting.Delivery.Regions
	}
	if err := created.SetDeliveryOptions(options, regions, s.clock.Now()); err != nil {
		return nil, err
	}

	if err := s.ready(ctx, created.Groups()); err != nil {
		return nil, err
	}

	if _, err := created.SetPromoCodes(snapshot.codes, s.clock.Now()); err != nil {
		return nil, err
	}
	return created, nil
}
