package participant

import (
	"context"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// ScheduleShopVisibility меняет справочник и планирует публикацию новой видимости.
func ScheduleShopVisibility(
	ctx context.Context,
	tx ports.Tx,
	tenant ids.TenantID,
	source ports.ShopVisibilitySource,
	available bool,
	now time.Time,
) (bool, error) {
	changed, err := tx.StoreCards().SetOfferVisibility(ctx, tenant, source, available)
	if err != nil || !changed {
		return changed, err
	}
	if available {
		return true, tx.Outbox().Enqueue(ctx, ports.ShopVisibilitySweepTask(tenant, ports.ShopVisibilityPage{}, now))
	}
	return true, tx.Outbox().Enqueue(ctx, ports.ShopVisibilityTask(tenant, now))
}
