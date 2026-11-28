package fake

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type buyers struct{ d *data }

type challenges struct{ d *data }

func (r buyers) FindByPhone(_ context.Context, phone buyer.Phone) (buyer.Buyer, error) {
	for _, b := range r.d.buyers {
		if b.Phone == phone {
			return b, nil
		}
	}

	return buyer.Buyer{}, buyer.ErrNotFound
}

func (r buyers) Get(_ context.Context, id ids.UUID) (buyer.Buyer, error) {
	b, ok := r.d.buyers[id]
	if !ok {
		return buyer.Buyer{}, buyer.ErrNotFound
	}

	return b, nil
}

func (r buyers) Add(_ context.Context, b buyer.Buyer) error {
	for _, existing := range r.d.buyers {
		if existing.Phone == b.Phone {
			return buyer.ErrExists
		}
	}

	r.d.buyers[b.ID] = b

	return nil
}

func (r challenges) Get(_ context.Context, id ids.UUID) (*buyer.Challenge, error) {
	state, ok := r.d.challenges[id]
	if !ok {
		return nil, buyer.ErrChallengeNotFound
	}

	return buyer.RestoreChallenge(state), nil
}

func (r challenges) FindByProviderRef(_ context.Context, ref string) (*buyer.Challenge, error) {
	for _, state := range r.d.challenges {
		if state.ProviderRef == ref {
			return buyer.RestoreChallenge(state), nil
		}
	}

	return nil, buyer.ErrChallengeNotFound
}

func (r challenges) Add(_ context.Context, c *buyer.Challenge) error {
	r.d.challenges[c.ID()] = c.State()
	c.MarkSaved()

	return nil
}

func (r challenges) Update(_ context.Context, c *buyer.Challenge) error {
	stored, ok := r.d.challenges[c.ID()]
	status, version := c.Origin()

	if !ok || stored.Status != status || stored.Version != version {
		return buyer.ErrChallengeConflict
	}

	r.d.challenges[c.ID()] = c.State()
	c.MarkSaved()

	return nil
}

// Challenge — проверка входа, если есть.
func (s *Store) Challenge(id ids.UUID) (buyer.ChallengeState, bool) {
	var (
		state buyer.ChallengeState
		ok    bool
	)

	s.read(func(d *data) { state, ok = d.challenges[id] })

	return state, ok
}

// Buyers — все покупатели.
func (s *Store) Buyers() []buyer.Buyer {
	var list []buyer.Buyer

	s.read(func(d *data) {
		for _, b := range d.buyers {
			list = append(list, b)
		}
	})

	return list
}
