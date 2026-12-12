package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"

	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const selectParticipantSellers = `SELECT p.tenant_id, p.slug, p.name, p.stage, p.delivery_settings,
    coalesce(t.status, '') FROM participants p LEFT JOIN tenants t ON t.tenant_id = p.tenant_id
    WHERE p.tenant_id = ANY($1::text[])`

// Sellers возвращает имена всей пачки без загрузки агрегатов.
func (r *Participants) Sellers(
	ctx context.Context,
	tenants []ids.TenantID,
) (participant.SellerBatch, error) {
	if len(tenants) == 0 {
		return participant.SellerBatch{Items: make(map[ids.TenantID]*participant.Seller)}, nil
	}
	sellers, err := readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: selectParticipantSellers, args: []any{tenants}},
		readParticipantSellers,
	)
	if err != nil {
		return sellers, fmt.Errorf("продавцы: %w", err)
	}
	return sellers, nil
}

func readParticipantSellers(rows core.Rows) (participant.SellerBatch, error) {
	result := participant.SellerBatch{Items: make(map[ids.TenantID]*participant.Seller)}
	for rows.Next() {
		var tenant ids.TenantID
		var state participant.State
		var status participant.TenantStatus
		var settings []byte
		if err := rows.Scan(&tenant, &state.Slug, &state.Name, &state.Stage, &settings, &status); err != nil {
			return participant.SellerBatch{}, err
		}
		var delivery *participant.DeliverySettings
		err := json.Unmarshal(settings, &delivery)
		if err == nil && delivery == nil {
			err = fmt.Errorf("ожидался объект, получен null")
		}
		if err != nil {
			if result.Failures == nil {
				result.Failures = make(map[ids.TenantID]error)
			}
			result.Failures[tenant] = fmt.Errorf("настройки доставки продавца: %w", err)
			continue
		}
		state.Delivery = *delivery
		state.TenantID = tenant
		record := participant.RestoreTenant(participant.TenantState{TenantID: tenant, Status: status})
		result.Items[tenant] = participant.SellerOf(participant.Restore(state), record)
	}
	return result, nil
}
