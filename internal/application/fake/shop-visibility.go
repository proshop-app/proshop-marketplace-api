package fake

import (
	"context"
	"sort"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (r storeCards) SetOfferVisibility(
	_ context.Context,
	tenant ids.TenantID,
	source ports.ShopVisibilitySource,
	available bool,
) (bool, error) {
	change := r.d.directory.changes[tenant]
	wasHidden := change.offerDisabled || change.offerInactive
	if source == ports.ShopVisibilityParticipant {
		change.offerDisabled = !available
	} else {
		change.offerInactive = !available
	}
	changed := wasHidden != (change.offerDisabled || change.offerInactive)
	if changed {
		r.d.directory.revision++
		change.revision, change.offerRevision = r.d.directory.revision, r.d.directory.revision
		change.card = ports.ShopDirectoryCard{}
	}
	r.d.directory.changes[tenant] = change
	return changed, nil
}

func (r storeCards) OfferVisibility(_ context.Context, tenant ids.TenantID) (ports.ShopOfferVisibility, error) {
	change := r.d.directory.changes[tenant]
	return ports.ShopOfferVisibility{
		TenantID: tenant,
		Revision: change.offerRevision,
		Hidden:   change.offerDisabled || change.offerInactive,
	}, nil
}

func (r storeCards) ChangedOfferVisibility(
	ctx context.Context,
	after ids.TenantID,
	limit int,
) ([]ports.ShopOfferVisibility, error) {
	var tenants []ids.TenantID
	for tenant, change := range r.d.directory.changes {
		if tenant > after && change.offerRevision > 0 {
			tenants = append(tenants, tenant)
		}
	}
	sort.Slice(tenants, func(i, j int) bool { return tenants[i] < tenants[j] })
	var changes []ports.ShopOfferVisibility
	for _, tenant := range tenants[:min(len(tenants), limit)] {
		change, _ := r.OfferVisibility(ctx, tenant)
		changes = append(changes, change)
	}
	return changes, nil
}

// SetShopVisibility подтверждает публикацию. У фейкового индекса нет кэша выдачи.
func (x *Index) SetShopVisibility(context.Context, ports.ShopOfferVisibility) error {
	return nil
}
