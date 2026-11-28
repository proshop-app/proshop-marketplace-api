package fake

import (
	"context"
	"errors"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type productKey struct {
	tenant  ids.TenantID
	product ids.ProductID
}

type products struct{ d *data }

type signals struct{ d *data }

func (r products) GetForUpdate(
	ctx context.Context,
	tenant ids.TenantID,
	product ids.ProductID,
) (*catalog.Product, error) {
	return r.Get(ctx, tenant, product)
}

func (r products) Get(_ context.Context, tenant ids.TenantID, product ids.ProductID) (*catalog.Product, error) {
	state, ok := r.d.products[productKey{tenant, product}]
	if !ok {
		return nil, catalog.ErrProductNotFound
	}

	return catalog.RestoreProduct(state), nil
}

func (r products) GetMany(ctx context.Context, keys []ids.OfferID) (map[ids.OfferID]*catalog.Product, error) {
	found := make(map[ids.OfferID]*catalog.Product, len(keys))
	for _, key := range keys {
		product, err := r.Get(ctx, key.Tenant, key.Product)
		if errors.Is(err, catalog.ErrProductNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		found[key] = product
	}
	return found, nil
}

func (r products) SaveMany(ctx context.Context, products []*catalog.Product) error {
	for _, product := range products {
		if err := r.Save(ctx, product); err != nil {
			return err
		}
	}
	return nil
}

func (r products) Save(_ context.Context, product *catalog.Product) error {
	state := product.State()
	key := productKey{state.TenantID, state.ProductID}

	if !versionMatches(
		r.d.products,
		key,
		product.OriginVersion(),
		func(s catalog.ProductState) int64 { return s.Version },
	) {
		return catalog.ErrConflict
	}

	old := r.d.products[key]
	changed := summaryInput(old) != summaryInput(state)
	if changed {
		r.d.storeSummaryPending[key] = true
	}
	if changed || old.Version == 0 {
		r.d.storeRanked[key] = summaryRank{at: state.ProjectedAt, revision: state.Revision}
	}
	r.d.products[key] = state
	product.MarkSaved()

	return nil
}

func (r signals) Get(_ context.Context, tenant ids.TenantID, product ids.ProductID) (*catalog.Signals, error) {
	state, ok := r.d.signals[productKey{tenant, product}]
	if !ok {
		return nil, catalog.ErrSignalsNotFound
	}

	return catalog.RestoreSignals(state), nil
}

func (r signals) Save(_ context.Context, s *catalog.Signals) error {
	state := s.State()
	key := productKey{state.TenantID, state.ProductID}

	if !versionMatches(r.d.signals, key, s.OriginVersion(), func(s catalog.SignalsState) int64 { return s.Version }) {
		return catalog.ErrConflict
	}

	r.d.signals[key] = state
	s.MarkSaved()

	return nil
}

func versionMatches[K comparable, V any](rows map[K]V, key K, origin int64, version func(V) int64) bool {
	stored, ok := rows[key]
	if origin == 0 {
		return !ok
	}

	return ok && version(stored) == origin
}

func (r products) Page(
	_ context.Context,
	tenant ids.TenantID,
	product ids.ProductID,
	limit int,
) ([]*catalog.Product, error) {
	o := offers(r)
	keys := o.keys(func(key productKey) bool {
		return after(key, ports.OfferKey{TenantID: tenant, ProductID: product})
	})
	out := []*catalog.Product{}
	for _, key := range keys {
		if len(out) == limit {
			break
		}
		out = append(out, catalog.RestoreProduct(r.d.products[key]))
	}
	return out, nil
}

// SeedProduct кладёт товар проекции.
func (s *Store) SeedProduct(state catalog.ProductState) {
	s.read(func(d *data) {
		key := productKey{state.TenantID, state.ProductID}
		d.products[key] = state
		d.storeRanked[key] = summaryRank{at: state.ProjectedAt, revision: state.Revision}
	})
}

// Product — товар проекции, если есть.
func (s *Store) Product(tenant ids.TenantID, product ids.ProductID) (catalog.ProductState, bool) {
	var (
		state catalog.ProductState
		ok    bool
	)

	s.read(func(d *data) { state, ok = d.products[productKey{tenant, product}] })

	return state, ok
}

// Signals — сигналы товара, если есть.
func (s *Store) Signals(tenant ids.TenantID, product ids.ProductID) (catalog.SignalsState, bool) {
	var (
		state catalog.SignalsState
		ok    bool
	)

	s.read(func(d *data) { state, ok = d.signals[productKey{tenant, product}] })

	return state, ok
}

// RemoveProduct моделирует отсутствие проекции товара.
func (s *Store) RemoveProduct(tenant ids.TenantID, product ids.ProductID) {
	s.read(func(d *data) { delete(d.products, productKey{tenant, product}) })
}
