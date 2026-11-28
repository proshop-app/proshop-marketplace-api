package fake

import (
	"context"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type carts struct{ d *data }

func (r carts) ByBuyer(_ context.Context, buyerID ids.UUID) (*cart.Cart, error) {
	state, ok := r.d.carts[buyerID]
	if !ok {
		return nil, cart.ErrNotFound
	}

	state.Lines = append([]cart.Line(nil), state.Lines...)

	return cart.Restore(state), nil
}

func (r carts) Save(_ context.Context, c *cart.Cart) error {
	state := c.State()
	stored, ok := r.d.carts[state.BuyerID]

	if (c.OriginVersion() == 0 && ok) || (c.OriginVersion() != 0 && (!ok || stored.Version != c.OriginVersion())) {
		return cart.ErrConflict
	}

	r.d.carts[state.BuyerID] = state
	c.MarkSaved()

	return nil
}

func (r carts) DeleteExpired(_ context.Context, before time.Time, limit int) (int64, error) {
	var removed int64

	for buyerID, state := range r.d.carts {
		if removed == int64(limit) {
			break
		}
		if state.ExpiresAt.Before(before) {
			delete(r.d.carts, buyerID)
			removed++
		}
	}

	return removed, nil
}

// SeedCart кладёт корзину.
func (s *Store) SeedCart(state cart.State) {
	s.read(func(d *data) { d.carts[state.BuyerID] = state })
}

// Cart — корзина покупателя, если есть.
func (s *Store) Cart(buyerID ids.UUID) (cart.State, bool) {
	var (
		state cart.State
		ok    bool
	)

	s.read(func(d *data) { state, ok = d.carts[buyerID] })

	return state, ok
}
