package postgres

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"

	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const participantBatch = `SELECT ` + participantColumns + ` FROM participants WHERE tenant_id = ANY($1::text[])`

// Batch читает полных участников только нужных магазинов одним запросом.
func (r *Participants) Batch(
	ctx context.Context,
	tenants []ids.TenantID,
) (map[ids.TenantID]*participant.Participant, error) {
	values := make([]string, 0, len(tenants))
	for _, tenant := range tenants {
		values = append(values, string(tenant))
	}
	return readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: participantBatch, args: []any{values}},
		func(rows core.Rows) (map[ids.TenantID]*participant.Participant, error) {
			result := map[ids.TenantID]*participant.Participant{}
			for rows.Next() {
				value, err := scanParticipant(rows)
				if err != nil {
					return nil, err
				}
				result[value.TenantID()] = value
			}
			return result, nil
		},
	)
}
