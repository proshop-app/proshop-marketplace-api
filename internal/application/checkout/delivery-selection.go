package checkout

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const updateRetryDelay = 10 * time.Millisecond

// Quote выбирает пункт выдачи и спрашивает расчёт у каждого продавца
// покупки. Продавец без этого перевозчика получает расчёт «недоступно» с причиной.
func (s *Service) Quote(
	ctx context.Context,
	buyerID, checkoutID ids.UUID,
	carrier delivery.Carrier,
	pointCode, city string,
) (checkout.State, error) {
	return s.selectDelivery(ctx, buyerID, checkoutID, carrier, pointCode, city)
}

func (s *Service) selectDelivery(
	ctx context.Context,
	buyerID, checkoutID ids.UUID,
	carrier delivery.Carrier,
	pointCode, city string,
) (checkout.State, error) {
	if _, err := delivery.NormalizeCity(city); err != nil {
		return checkout.State{}, err
	}
	c, err := s.LoadForBuyer(ctx, buyerID, checkoutID)
	if err != nil {
		return checkout.State{}, err
	}
	if c.Status() != checkout.StatusDraft {
		return checkout.State{}, checkout.ErrNotDraft
	}

	groups, err := selectionGroups(c, carrier, pointCode, city)
	if err != nil {
		return c.State(), err
	}

	point, err := s.points.Point(ctx, buyerID, carrier, pointCode, city)
	if err != nil {
		return checkout.State{}, err
	}
	selection := checkout.Selection{
		Carrier:         carrier,
		PickupPointCode: point.Code,
		City:            point.City,
		Address:         point.Address,
		RegionCode:      point.RegionCode,
	}

	quotes := s.quote(ctx, groups, selection)

	choose := func(c *checkout.Checkout, now time.Time) error {
		return c.SelectDelivery(selection, quotes, now)
	}
	return s.retrySelection(ctx, buyerID, checkoutID, s.saveSelectedDelivery, choose)
}

func (s *Service) updateSelection(
	ctx context.Context,
	buyerID, checkoutID ids.UUID,
	after func(context.Context, ports.Tx, *checkout.Checkout) error,
	mutate func(*checkout.Checkout, time.Time) error,
) (checkout.State, error) {
	var previous, state checkout.State
	var purchases []ports.NewTask
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		c, err := tx.Checkouts().GetForUpdate(ctx, checkoutID)
		if err != nil {
			return err
		}
		if c.BuyerID() != buyerID {
			return checkout.ErrNotFound
		}
		previous = c.State()
		if err := mutate(c, s.clock.Now()); err != nil {
			return err
		}
		s.reportEarlyRejections(tx, c)

		if after != nil {
			if err := after(ctx, tx, c); err != nil {
				return err
			}
		}
		state = c.State()
		if state.Version != previous.Version {
			if err := tx.Checkouts().Update(ctx, c); err != nil {
				return err
			}
		}

		s.observeTransitions(tx, previous, state)
		s.collectSearchPurchases(ctx, tx, previous, state, &purchases)

		return nil
	})

	if err == nil && state.Version != previous.Version {
		s.enqueueSearchPurchases(ctx, purchases)
	}

	return state, buyerReadError(ctx, buyerID, err, s.observer)
}

func saveBuyerPickup(ctx context.Context, tx ports.Tx, c *checkout.Checkout) error {
	if selection := c.Delivery(); selection != nil {
		repo := tx.BuyerFeatures()
		if err := repo.Lock(ctx, c.BuyerID()); err != nil {
			return err
		}
		profile, err := repo.Profile(ctx, c.BuyerID())
		if err != nil {
			return err
		}
		changed, err := profile.SelectPickup(buyer.Pickup{
			Provider:   string(selection.Carrier),
			Code:       selection.PickupPointCode,
			City:       selection.City,
			Address:    selection.Address,
			RegionCode: selection.RegionCode,
		})
		if err != nil {
			return err
		}
		if changed {
			if err := repo.SaveProfile(ctx, c.BuyerID(), profile); err != nil {
				return err
			}
		}
	}
	return nil
}

// retrySelection не отдаёт покупателю конфликт с независимой группой той же покупки.
func (s *Service) retrySelection(
	ctx context.Context,
	buyerID, id ids.UUID,
	after func(context.Context, ports.Tx, *checkout.Checkout) error,
	mutate func(*checkout.Checkout, time.Time) error,
) (checkout.State, error) {
	for {
		state, err := s.updateSelection(ctx, buyerID, id, after, mutate)
		if !errors.Is(err, checkout.ErrConflict) && !errors.Is(err, cart.ErrConflict) {
			return state, err
		}
		if err := waitUpdate(ctx); err != nil {
			return checkout.State{}, err
		}
	}
}

func waitUpdate(ctx context.Context) error {
	timer := time.NewTimer(updateRetryDelay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func selectionGroups(
	c *checkout.Checkout, carrier delivery.Carrier, pointCode, city string,
) ([]checkout.Group, error) {
	selected := c.Delivery()
	for _, group := range c.Groups() {
		uncreated := group.Status == "" || group.Status == checkout.GroupDeliveryRequoted || group.Excluded()
		if group.OrderID == "" && uncreated {
			continue
		}
		if selected == nil || selected.Carrier != carrier || selected.PickupPointCode != pointCode ||
			!strings.EqualFold(selected.City, strings.TrimSpace(city)) {
			return nil, checkout.ErrSnapshotChanged
		}
	}
	return c.Groups(), nil
}

func (s *Service) saveSelectedDelivery(ctx context.Context, tx ports.Tx, c *checkout.Checkout) error {
	if err := saveBuyerPickup(ctx, tx, c); err != nil {
		return err
	}
	if err := s.enqueueCancellations(ctx, tx, c); err != nil {
		return err
	}
	return s.returnItems(ctx, tx, c)
}
