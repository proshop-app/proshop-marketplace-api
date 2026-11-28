package fake

import (
	"context"
	"sort"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type offers struct{ d *data }

func (o offers) state(key productKey) ports.OfferState {
	visibility := o.d.directory.changes[key.tenant]
	state := ports.OfferState{
		Product:                catalog.RestoreProduct(o.d.products[key]),
		StoreSummaryPending:    o.d.storeSummaryPending[key],
		ShopHidden:             visibility.offerDisabled || visibility.offerInactive,
		ShopVisibilityRevision: visibility.offerRevision,
	}
	if v, ok := o.d.moderation.verdicts[key]; ok {
		state.Verdict = moderation.RestoreVerdict(v)
	}

	if signals, ok := o.d.signals[key]; ok {
		state.Signals = catalog.RestoreSignals(signals)
	}
	if p, ok := o.d.participants[key.tenant]; ok {
		state.Participant = participant.Restore(p)
	}
	if tenant, ok := o.d.tenants[key.tenant]; ok {
		state.Tenant = participant.RestoreTenant(tenant)
	}

	return state
}

func (o offers) keys(match func(productKey) bool) []productKey {
	keys := make([]productKey, 0)
	for key := range o.d.products {
		if match(key) {
			keys = append(keys, key)
		}
	}

	sort.Slice(keys, func(i, j int) bool {
		if keys[i].tenant != keys[j].tenant {
			return keys[i].tenant < keys[j].tenant
		}

		return keys[i].product < keys[j].product
	})

	return keys
}

func (o offers) page(keys []productKey, limit int) []ports.OfferState {
	states := make([]ports.OfferState, 0, limit)
	for _, key := range keys {
		if len(states) == limit {
			break
		}

		states = append(states, o.state(key))
	}

	return states
}

func after(key productKey, position ports.OfferKey) bool {
	if key.tenant != position.TenantID {
		return key.tenant > position.TenantID
	}

	return key.product > position.ProductID
}

func (o offers) Offer(_ context.Context, tenant ids.TenantID, product ids.ProductID) (ports.OfferState, error) {
	key := productKey{tenant, product}
	if _, ok := o.d.products[key]; !ok {
		return ports.OfferState{}, catalog.ErrProductNotFound
	}

	return o.state(key), nil
}

func (o offers) TenantOffers(
	_ context.Context,
	tenant ids.TenantID,
	afterProduct ids.ProductID,
	limit int,
) ([]ports.OfferState, error) {
	keys := o.keys(func(key productKey) bool {
		return key.tenant == tenant && key.product > afterProduct
	})

	return o.page(keys, limit), nil
}

func (o offers) ParticipantOffers(_ context.Context, position ports.OfferKey, limit int) ([]ports.OfferState, error) {
	keys := o.keys(func(key productKey) bool {
		_, ok := o.d.participants[key.tenant]

		return ok && after(key, position)
	})

	return o.page(keys, limit), nil
}

// Batch — читает состояния предложений одним запросом к проекции.
func (o offers) Batch(_ context.Context, keys []ids.OfferID) ([]ports.OfferState, error) {
	result := []ports.OfferState{}
	for _, key := range keys {
		k := productKey{key.Tenant, key.Product}
		if _, ok := o.d.products[k]; ok {
			result = append(result, o.state(k))
		}
	}
	return result, nil
}
