package checkout

import (
	"context"
	"errors"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Confirm перепроверяет цены и наличие у магазинов, пересчитывает
// устаревшую доставку и подтверждает покупку. Подтверждённая покупка
// отдаётся как есть. Изменились цены — покупка обновляется и ждёт
// подтверждения заново (checkout.ErrChanged).
func (s *Service) Confirm(ctx context.Context, buyerID, checkoutID ids.UUID) (checkout.State, error) {
	c, err := s.LoadForBuyer(ctx, buyerID, checkoutID)
	if err != nil {
		return checkout.State{}, err
	}
	if c.Status() == checkout.StatusConfirmed {
		return c.State(), nil
	}
	if c.Delivery() == nil {
		return checkout.State{}, checkout.ErrDeliveryNotSelected
	}
	available := false
	for _, g := range c.Groups() {
		if g.Quote != nil && g.Quote.Status == delivery.QuoteAvailable {
			available = true
		}
	}
	if !available {
		return c.State(), checkout.ErrDeliveryUnavailable
	}

	reviewed, reviewChanged, err := s.reviewReadiness(ctx, c)
	if err != nil {
		return reviewed, err
	}
	if reviewChanged {
		return reviewed, checkout.ErrDeliveryChanged
	}
	if c.NeedsOrderConfirmation() {
		return s.retrySelection(ctx, buyerID, checkoutID, nil, func(current *checkout.Checkout, now time.Time) error {
			return current.Confirm(now)
		})
	}
	checks, err := s.check(ctx, c.Groups())
	if err != nil {
		return checkout.State{}, s.verifyOnPromoError(ctx, buyerID, err)
	}

	repriced, err := s.repriceConfirmation(ctx, buyerID, checkoutID, c, checks)
	if err != nil {
		return repriced, err
	}
	return s.confirmQuoted(ctx, buyerID, checkoutID, checkout.Restore(repriced))
}

func (s *Service) repriceConfirmation(
	ctx context.Context, buyerID, checkoutID ids.UUID, c *checkout.Checkout,
	checks map[ids.OfferID]checkout.PriceCheck,
) (checkout.State, error) {
	var changed bool
	expected := c.State().Version

	repriced, err := s.update(
		ctx,
		buyerID,
		checkoutID,
		func(c *checkout.Checkout, now time.Time) error {
			if c.State().Version != expected {
				return checkout.ErrConflict
			}
			var err error
			changed, err = c.Reprice(checks, now)

			return err
		},
	)
	if err != nil {
		if errors.Is(err, checkout.ErrOfferUnavailable) {
			s.verifyCart(ctx, buyerID)
		}
		return checkout.State{}, err
	}
	if changed {
		s.verifyCart(ctx, buyerID)
		return repriced, checkout.ErrChanged
	}

	return repriced, nil
}

func (s *Service) confirmQuoted(
	ctx context.Context, buyerID, checkoutID ids.UUID, c *checkout.Checkout,
) (checkout.State, error) {
	expected := c.State().Version

	stale := map[ids.TenantID]bool{}
	for _, tenant := range c.NeedsQuote(s.clock.Now()) {
		stale[tenant] = true
	}

	var requoted map[ids.TenantID]delivery.Quote

	if len(stale) > 0 {
		var groups []checkout.Group
		for _, group := range c.Groups() {
			if stale[group.TenantID] && (group.Quote == nil || group.Quote.Status == delivery.QuoteAvailable) {
				groups = append(groups, group)
			}
		}

		requoted = s.groupQuotes(ctx, groups, c.Delivery())
	}

	var confirmErr error
	deliveryChanged := false
	for _, group := range c.Groups() {
		if q, found := requoted[group.TenantID]; found && !group.Excluded() {
			if q.Reason == delivery.ReasonSellerUnreachable {
				return c.State(), checkout.ErrSellerUnavailable
			}
			deliveryChanged = deliveryChanged || group.DeliveryChanged(q)
		}
	}

	state, err := s.update(
		ctx,
		buyerID,
		checkoutID,
		func(c *checkout.Checkout, now time.Time) error {
			if c.State().Version != expected {
				return checkout.ErrConflict
			}
			if len(requoted) > 0 {
				if err := c.Requote(requoted, now); err != nil {
					return err
				}
			}

			// расчёты сохраняются, даже если подтверждение не прошло: покупатель увидит причину
			if deliveryChanged {
				confirmErr = checkout.ErrDeliveryChanged
			} else {
				confirmErr = c.Confirm(now)
			}

			return nil
		},
	)
	if err != nil {
		return checkout.State{}, err
	}

	return state, confirmErr
}

// quote спрашивает расчёт у продавцов параллельно, каждого — со своим сроком
// ожидания. Не ответивший продавец получает расчёт «магазин не ответил».
