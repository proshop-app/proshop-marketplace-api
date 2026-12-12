package postgres

import (
	"context"
	"slices"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"

	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const pickupSourceTenants = `SELECT p.tenant_id FROM participants p
    JOIN tenants t ON t.tenant_id = p.tenant_id
    WHERE p.stage = 'connected'
        AND p.delivery_valid
        AND t.status = 'active'
        AND p.enabled`
const pickupSourceCursor = ` AND p.tenant_id > $1 ORDER BY p.tenant_id LIMIT $2`
const pickupVisibleSources = pickupSourceTenants + pickupSourceCursor

// PickupSources читает только id ограниченной пачки из частичного индекса видимых магазинов.
func (r *Participants) PickupSources(
	ctx context.Context,
	carrier string,
	after ids.TenantID,
	limit int,
) ([]ids.TenantID, error) {
	query := pickupVisibleSources
	if !slices.ContainsFunc(delivery.Carriers(), func(item delivery.CarrierInfo) bool {
		return string(item.Code) == carrier
	}) {
		return nil, delivery.ErrInvalidCarrier
	}
	return readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: query, args: []any{string(after), limit}},
		func(rows core.Rows) ([]ids.TenantID, error) {
			result := []ids.TenantID{}
			for rows.Next() {
				var tenant ids.TenantID
				if err := rows.Scan(&tenant); err != nil {
					return nil, err
				}
				result = append(result, tenant)
			}
			return result, nil
		},
	)
}
