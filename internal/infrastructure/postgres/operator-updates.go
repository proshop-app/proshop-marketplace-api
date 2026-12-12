package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
)

const (
	// Очистка удаляет строки физически. Учитываем курсор уже существующей записи очистки магазина.
	selectOperatorUpdates = `WITH purge AS MATERIALIZED (
		SELECT (SELECT updated_at FROM marketplace_tenant_deletions
			WHERE updated_at IS NOT NULL ORDER BY updated_at DESC LIMIT 1) AS updated_at
	)
	SELECT
		COALESCE((extract(epoch FROM greatest(purge.updated_at, (SELECT updated_at FROM participants
			ORDER BY updated_at DESC LIMIT 1))) * 1000000)::bigint, 0),
		(SELECT count(*) FROM participants WHERE ` + participantWaiting + `),
		COALESCE((extract(epoch FROM greatest(purge.updated_at, (SELECT updated_at FROM moderation_cases
			ORDER BY updated_at DESC LIMIT 1))) * 1000000)::bigint, 0),
		(SELECT count(id) FROM moderation_cases WHERE ` + moderationWaiting + `),
		COALESCE((extract(epoch FROM (SELECT dispute_changed_at FROM marketplace_returns
			WHERE dispute_changed_at IS NOT NULL ORDER BY dispute_changed_at DESC LIMIT 1)) * 1000000)::bigint, 0),
		COALESCE((extract(epoch FROM (SELECT failure_changed_at FROM money_refunds
			WHERE failure_changed_at IS NOT NULL ORDER BY failure_changed_at DESC LIMIT 1)) * 1000000)::bigint, 0),
		(SELECT count(*) FROM money_refunds WHERE state = 'failed'),
		(extract(epoch FROM statement_timestamp()) * 1000000)::bigint
	FROM purge`
	countParticipantArrivals = `SELECT count(*) FROM participants WHERE created_at > $1 AND created_at <= $2`
	countModerationArrivals  = `SELECT count(*) FROM moderation_cases WHERE opened_at > $1 AND opened_at <= $2`
)

// OperatorUpdates читает версии, очереди и поступления по индексам.
type OperatorUpdates struct {
	pool *pgxpool.Pool
}

// NewOperatorUpdates использует пул запросов оператора.
func NewOperatorUpdates(pool *core.ClassPool) *OperatorUpdates {
	return &OperatorUpdates{pool: pool.Native()}
}

// ReadOperatorUpdates читает версии и счётчики в одном снимке PostgreSQL.
func (r *OperatorUpdates) ReadOperatorUpdates(ctx context.Context) (ports.OperatorUpdates, error) {
	var result ports.OperatorUpdates
	err := r.pool.QueryRow(ctx, selectOperatorUpdates).Scan(
		&result.Participants.Version,
		&result.Participants.Waiting,
		&result.Moderation.Version,
		&result.Moderation.Waiting,
		&result.ReturnDisputes.Version,
		&result.MoneyRefunds.Version,
		&result.MoneyRefunds.Waiting,
		&result.ObservedAt,
	)
	return result, err
}

// CountOperatorArrivals читает только диапазон поступлений открытого списка.
func (r *OperatorUpdates) CountOperatorArrivals(
	ctx context.Context, section ports.OperatorList, after, through time.Time,
) (int64, error) {
	query := countParticipantArrivals
	if section == ports.OperatorModeration {
		query = countModerationArrivals
	}
	var count int64
	err := r.pool.QueryRow(ctx, query, after, through).Scan(&count)
	return count, err
}
