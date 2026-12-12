package postgres

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Значения статусов сохраняются в БД и проверяются ограничениями схемы.
const (
	insertParticipantDecision = `INSERT INTO participant_decisions
 (id, tenant_id, operator_id, operator_name, action, value, reason, note, at, reason_message, actor, previous_value)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`
	listParticipantDecisions = `SELECT id, tenant_id, operator_id, operator_name,
 action, value, reason, note, at, reason_message, actor, previous_value
 FROM participant_decisions WHERE tenant_id = $1 ORDER BY at DESC, id DESC LIMIT $2 OFFSET $3`
	countParticipantDecisions = `SELECT count(*) FROM participant_decisions WHERE tenant_id = $1`
)

// ParticipantDecisions не предоставляет операций изменения истории.
type ParticipantDecisions struct {
	connection *core.Connection
}

// Add добавляет решение без изменения прежних записей.
func (r *ParticipantDecisions) Add(ctx context.Context, d participant.DecisionRecord) error {
	if d.Actor == "" {
		d.Actor = "operator"
	}
	_, err := r.connection.ExecNative(
		ctx,
		insertParticipantDecision,
		d.ID,
		d.TenantID,
		d.Operator.ID,
		d.Operator.Name,
		d.Action,
		d.Value,
		d.Reason,
		d.Note,
		d.At,
		d.ReasonMessage,
		d.Actor,
		d.PreviousValue,
	)
	return err
}

// List ограничивает объём чтения для операторского сценария.
func (r *ParticipantDecisions) List(
	ctx context.Context,
	tenant ids.TenantID,
	page participant.Page,
) ([]participant.DecisionRecord, int, error) {
	var total int
	if err := r.connection.ScanNative(ctx, countParticipantDecisions, []any{tenant}, &total); err != nil {
		return nil, 0, err
	}
	items, err := readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: listParticipantDecisions, args: []any{tenant, page.Limit, page.Offset}},
		func(rows core.Rows) ([]participant.DecisionRecord, error) {
			result := []participant.DecisionRecord{}
			for rows.Next() {
				d, err := scanParticipantDecision(rows)
				if err != nil {
					return nil, err
				}
				result = append(result, d)
			}
			return result, nil
		},
	)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func scanParticipantDecision(row rowScanner) (participant.DecisionRecord, error) {
	var d participant.DecisionRecord
	err := row.Scan(
		&d.ID,
		&d.TenantID,
		&d.Operator.ID,
		&d.Operator.Name,
		&d.Action,
		&d.Value,
		&d.Reason,
		&d.Note,
		&d.At,
		&d.ReasonMessage,
		&d.Actor,
		&d.PreviousValue,
	)
	return d, err
}
