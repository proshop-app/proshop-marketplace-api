package fake

import (
	"context"
	"sort"

	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type participants struct{ d *data }

func (r participants) Get(_ context.Context, id ids.TenantID) (*participant.Participant, error) {
	state, ok := r.d.participants[id]
	if !ok {
		return nil, participant.ErrNotFound
	}

	return participant.Restore(state), nil
}

func (r participants) List(_ context.Context, page participant.Page) ([]*participant.Participant, int, error) {
	states := make([]participant.State, 0, len(r.d.participants))
	for _, state := range r.d.participants {
		if (page.Trust == "" || state.Trust == page.Trust) &&
			(page.Stage == "" || state.Stage == page.Stage) &&
			(!page.Queue || participant.Restore(state).InQueue()) {
			states = append(states, state)
		}
	}

	sort.Slice(states, func(i, j int) bool {
		if !states[i].CreatedAt.Equal(states[j].CreatedAt) {
			return states[i].CreatedAt.Before(states[j].CreatedAt)
		}

		return states[i].TenantID < states[j].TenantID
	})

	total := len(states)
	items := make([]*participant.Participant, 0)

	for i := page.Offset; i < total && len(items) < page.Limit; i++ {
		items = append(items, participant.Restore(states[i]))
	}

	return items, total, nil
}

func (r participants) TenantIDsAfter(_ context.Context, after ids.TenantID, limit int) ([]ids.TenantID, error) {
	keys := make([]ids.TenantID, 0, len(r.d.participants))
	for key := range r.d.participants {
		if key > after {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys[:min(len(keys), limit)], nil
}

func (r participants) Add(_ context.Context, p *participant.Participant) error {
	state := p.State()
	if _, ok := r.d.participants[state.TenantID]; ok {
		return participant.ErrAlreadyExists
	}

	for _, other := range r.d.participants {
		if other.Slug == state.Slug {
			return participant.ErrSlugTaken
		}
	}

	r.d.participants[state.TenantID] = state
	p.MarkSaved()

	return nil
}

func (r participants) Update(_ context.Context, p *participant.Participant) error {
	state := p.State()
	stored, ok := r.d.participants[state.TenantID]

	if !ok || stored.Stage != p.Origin().Stage || stored.Version != p.Origin().Version {
		return participant.ErrConflict
	}

	for id, other := range r.d.participants {
		if id != state.TenantID && other.Slug == state.Slug {
			return participant.ErrSlugTaken
		}
	}

	r.d.participants[state.TenantID] = state
	p.MarkSaved()

	return nil
}

func (r participants) Count(_ context.Context, page participant.Page) (int, error) {
	count := 0
	for _, state := range r.d.participants {
		if (page.Trust == "" || state.Trust == page.Trust) &&
			(page.Stage == "" || state.Stage == page.Stage) &&
			(!page.Queue || participant.Restore(state).InQueue()) {
			count++
		}
	}
	return count, nil
}

func (r participants) Sellers(_ context.Context, tenants []ids.TenantID) (participant.SellerBatch, error) {
	result := make(map[ids.TenantID]*participant.Seller)
	for _, tenant := range tenants {
		if p, ok := r.d.participants[tenant]; ok {
			record := participant.RestoreTenant(r.d.tenants[tenant])
			result[tenant] = participant.SellerOf(participant.Restore(p), record)
		}
	}
	return participant.SellerBatch{Items: result}, nil
}

func (r participants) Batch(
	ctx context.Context,
	tenants []ids.TenantID,
) (map[ids.TenantID]*participant.Participant, error) {
	result := map[ids.TenantID]*participant.Participant{}
	for _, tenant := range tenants {
		if state, ok := r.d.participants[tenant]; ok {
			result[tenant] = participant.Restore(state)
		}
	}
	return result, nil
}

// SeedParticipant кладёт участника.
func (s *Store) SeedParticipant(state participant.State) {
	s.read(func(d *data) { d.participants[state.TenantID] = state })
}

// Participant возвращает сохранённого участника.
func (s *Store) Participant(id ids.TenantID) (participant.State, bool) {
	var (
		state participant.State
		ok    bool
	)

	s.read(func(d *data) { state, ok = d.participants[id] })

	return state, ok
}

// RemoveParticipant моделирует исчезнувшую запись проекции.
func (s *Store) RemoveParticipant(id ids.TenantID) {
	s.read(func(d *data) { delete(d.participants, id) })
}
