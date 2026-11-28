package fake

import (
	"context"
	"sort"

	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type registry struct{ d *data }

func (r registry) Get(_ context.Context, id ids.TenantID) (*participant.Tenant, error) {
	state, ok := r.d.tenants[id]
	if !ok {
		return nil, participant.ErrTenantNotFound
	}

	return participant.RestoreTenant(state), nil
}

func (r registry) Save(_ context.Context, tenant *participant.Tenant) error {
	state := tenant.State()
	stored, ok := r.d.tenants[state.TenantID]

	if (tenant.OriginVersion() == 0 && ok) ||
		(tenant.OriginVersion() != 0 && (!ok || stored.Version != tenant.OriginVersion())) {
		return participant.ErrTenantConflict
	}

	r.d.tenants[state.TenantID] = state
	tenant.MarkSaved()

	return nil
}

func (r registry) List(_ context.Context, after ids.TenantID, limit int) ([]*participant.Tenant, error) {
	keys := []ids.TenantID{}
	for id, state := range r.d.tenants {
		if id > after && state.Status == participant.TenantActive {
			keys = append(keys, id)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	result := []*participant.Tenant{}
	for _, id := range keys[:min(limit, len(keys))] {
		result = append(result, participant.RestoreTenant(r.d.tenants[id]))
	}
	return result, nil
}

func (r registry) Batch(_ context.Context, keys []ids.TenantID) (map[ids.TenantID]*participant.Tenant, error) {
	result := map[ids.TenantID]*participant.Tenant{}
	for _, key := range keys {
		if state, ok := r.d.tenants[key]; ok {
			result[key] = participant.RestoreTenant(state)
		}
	}
	return result, nil
}

// SeedTenant кладёт запись реестра.
func (s *Store) SeedTenant(state participant.TenantState) {
	s.read(func(d *data) { d.tenants[state.TenantID] = state })
}

// Tenant — запись реестра, если есть.
func (s *Store) Tenant(id ids.TenantID) (participant.TenantState, bool) {
	var (
		state participant.TenantState
		ok    bool
	)

	s.read(func(d *data) { state, ok = d.tenants[id] })

	return state, ok
}

// RemoveTenant моделирует исчезнувшую запись реестра.
func (s *Store) RemoveTenant(id ids.TenantID) {
	s.read(func(d *data) { delete(d.tenants, id) })
}
