package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	insertMarketplacePayment = `
		INSERT INTO marketplace_payments (id, currency, mode) VALUES ($1, 'RUB', 'test')
		ON CONFLICT DO NOTHING`
	captureMoneyShares = `
		INSERT INTO money_refund_shares (
			purchase_id, tenant_id, order_id, payment_id, external_checkout_id, amount, outbound, paid_lines
		)
		SELECT $1, value->>'tenantId', value->>'orderId', $1, value->>'externalCheckoutId',
		       (value->>'amountMinor')::bigint, (value->>'outboundMinor')::bigint, value->'lines'
		FROM jsonb_array_elements($2::jsonb)
		ORDER BY value->>'tenantId'
		ON CONFLICT (purchase_id, tenant_id) DO NOTHING`
	confirmMoneyShares = `
		WITH candidates AS MATERIALIZED (
			SELECT s.purchase_id, s.tenant_id, s.version
			FROM money_refund_shares s JOIN jsonb_each_text($2::jsonb) p ON p.key = s.tenant_id
			WHERE s.purchase_id = $1 AND s.order_id = p.value AND s.payment_id IS NOT NULL AND NOT s.confirmed
			ORDER BY s.tenant_id
			FOR NO KEY UPDATE OF s
		), confirmed AS (
			UPDATE money_refund_shares s
			SET confirmed = true,
			    version = s.version + 1
			FROM candidates c
			WHERE s.purchase_id = c.purchase_id AND s.tenant_id = c.tenant_id AND s.version = c.version
			RETURNING s.purchase_id, s.tenant_id
		), scheduled AS (
			INSERT INTO outbox (kind, tenant_id, dedup_key, payload, next_at, created_at)
			SELECT $4::text, o.tenant_id, $4 || ':' || o.id, to_jsonb(o.id), $3, $3
			FROM confirmed c JOIN money_refunds o USING (purchase_id, tenant_id)
			WHERE o.state = 'pending' AND o.stage IN ('checking_payment', 'reconciling')
			  AND (o.stage = 'checking_payment' OR o.failure_code = 'PAYMENT_UNCONFIRMED')
			ORDER BY o.tenant_id, o.id
			` + mergePendingTasks + `
			RETURNING id
		) SELECT EXISTS (SELECT 1 FROM scheduled),
			(SELECT count(*) FROM candidates) = (SELECT count(*) FROM confirmed)`
	markMoneyRefundFact = `
		INSERT INTO processed_events (id, processed_at, money_refund_digest) VALUES ($1, $2, $3)
		ON CONFLICT DO NOTHING`
	readMoneyRefundDigest    = `SELECT coalesce(money_refund_digest, '') FROM processed_events WHERE id = $1`
	selectMoneyRefundAddress = `
		SELECT 1 FROM checkout_groups
		WHERE checkout_id = $1 AND tenant_id = $2 AND external_checkout_id = $3
		  AND order_progress->>'OrderID' = $4
		`
	lockMoneyShareForFact = `
		WITH s AS MATERIALIZED (
			SELECT * FROM money_refund_shares WHERE purchase_id = $1 AND tenant_id = $2 FOR NO KEY UPDATE
		)
		SELECT ` + refundShareFields + `, ` + refundOperationFields + `, ` + refundOperationDetails + `
		FROM s LEFT JOIN money_refunds mr
		ON mr.purchase_id = s.purchase_id AND mr.tenant_id = s.tenant_id AND mr.kind = $3 AND mr.basis_id = $4`
	lockMoneyShareForOperation = `
		WITH s AS MATERIALIZED (
			SELECT s.* FROM money_refund_shares s JOIN money_refunds mr USING (purchase_id, tenant_id)
			WHERE mr.id = $1 FOR NO KEY UPDATE OF s
		)
		SELECT ` + refundShareFields + `, ` + refundOperationFields + `, ` + refundOperationDetails + `,
		       ` + refundAttemptFields + `
		FROM s JOIN money_refunds mr USING (purchase_id, tenant_id)
		LEFT JOIN money_refund_attempts a ON a.refund_id = mr.id AND a.attempt_no = mr.attempt_no
		WHERE mr.id = $1 FOR UPDATE OF mr`
	updateMoneyShare = `
		UPDATE money_refund_shares
		SET version = version + 1,
		    blocked = $4,
		    kind = $5,
		    accepted = $6,
		    assigned = $7,
		    reserved = $8,
		    succeeded = $9,
		    pending_count = $10,
		    pending_known = $11,
		    pending_unknown_count = $12,
		    failed_count = $13,
		    failed_known = $14,
		    failed_unknown_count = $15,
		    not_required_count = $16,
		    summary_at = $17
		WHERE purchase_id = $1 AND tenant_id = $2 AND version = $3`
	insertMoneyShare = `
		INSERT INTO money_refund_shares (
			purchase_id, tenant_id, order_id, version, blocked, kind, accepted, assigned, reserved, succeeded,
			pending_count, pending_known, pending_unknown_count, failed_count, failed_known, failed_unknown_count,
			not_required_count, summary_at
		) VALUES ($1,$2,$3,1,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) ON CONFLICT DO NOTHING`
	insertMoneyRefund = `
		INSERT INTO money_refunds (
			id, state, stage, version, next_check_at, updated_at, failure_code, receipt_status, succeeded_at,
			attempt_no, calculation_version, amount, goods, outbound, ranges,
			purchase_id, tenant_id, order_id, kind, basis_id, digest, created_at, external_checkout_id,
			fact_at, accepted_items, confirmed_by, confirmed_at, outbound_shipment_id, carrier, event_id,
			source_revision
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,
		          $25,$26,$27,$28,$29,$30,$31) ON CONFLICT DO NOTHING`
	updateMoneyRefund = `
		UPDATE money_refunds
		SET state = $2,
		    stage = $3,
		    version = $4,
		    next_check_at = $5,
		    updated_at = $6,
		    failure_code = $7,
		    receipt_status = $8,
		    succeeded_at = $9,
		    attempt_no = $10,
		    calculation_version = $11,
		    amount = $12,
		    goods = $13,
		    outbound = $14,
		    ranges = $15,
		    delivery = 'pending',
		    projection_error = NULL,
		    failure_changed_at = CASE WHEN (state = 'failed') <> ($2 = 'failed')
		        THEN clock_timestamp() ELSE failure_changed_at END
		WHERE id = $1 AND state = $16 AND version = $4 - 1`
	saveMoneyAttempt = `
		INSERT INTO money_refund_attempts (
		    refund_id, attempt_no, attempt_key, provider_id, request_digest,
		    state, started_at, checked_at, request, result
		) VALUES ($1,$2,$3,nullif($4,''),$5,$6,$7,$8,$9,$10)
		ON CONFLICT (refund_id, attempt_no) DO UPDATE
		SET provider_id = EXCLUDED.provider_id,
		    state = EXCLUDED.state,
		    checked_at = EXCLUDED.checked_at,
		    result = EXCLUDED.result
		WHERE money_refund_attempts.attempt_key = EXCLUDED.attempt_key`
	matchProjectionTask = ` AND o.kind = $6 AND o.payload = to_jsonb(r.refund_id)`
	// Сначала фиксируем адресную версию операции, затем отмечаем только нашу аренду.
	// Такой порядок совпадает с сохранением операции и постановкой проекции.
	saveMoneyRefundDelivery = `
		WITH locked AS MATERIALIZED (
			SELECT id FROM money_refunds WHERE id = $3 AND version = $4 FOR NO KEY UPDATE
		), scope AS MATERIALIZED (
			SELECT coalesce((SELECT id FROM locked), $3::uuid) AS id,
			       EXISTS (SELECT 1 FROM locked) AS matched
		), results AS MATERIALIZED (
			SELECT $1::bigint AS id, $2::integer AS attempts, $7::timestamptz AS at, $8::timestamptz AS next_at,
			       $9::text AS failure_reason, $10::integer AS unknown_failures, $11::text AS error, s.id AS refund_id
			FROM scope s
		), done AS (
			` + deleteResolvedTasks + matchProjectionTask + `
			RETURNING o.id
		), kept AS (
			` + keepResolvedTasks + matchProjectionTask + `
			RETURNING o.id
		), resolved AS (
			SELECT id FROM done UNION ALL SELECT id FROM kept
		), marked AS (
			UPDATE money_refunds mr
			SET delivery = coalesce(nullif($5, ''), mr.delivery),
			    projection_error = nullif($12, '')
			FROM scope s
			WHERE s.matched AND mr.id = s.id AND mr.version = $4 AND mr.delivery = 'pending'
			  AND EXISTS (SELECT 1 FROM resolved)
		)
		SELECT EXISTS (SELECT 1 FROM resolved)`
	selectMoneyRetry = `
		SELECT refund_id, expected_version, actor, accepted_version, accepted_at
		FROM money_refund_commands WHERE id = $1`
	insertMoneyRetry = `
		INSERT INTO money_refund_commands (id, refund_id, expected_version, actor, accepted_version, accepted_at)
		VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`
)

type refundWrites struct {
	db   *gorm.DB
	wake func(string, time.Time)
}

func (r refundWrites) Capture(ctx context.Context, id ids.UUID, shares []moneyrefund.Payment) error {
	if len(shares) == 0 {
		return nil
	}
	if _, err := core.ExecSQL(ctx, r.db, insertMarketplacePayment, id); err != nil {
		return err
	}
	raw, err := json.Marshal(shares)
	if err != nil {
		return err
	}
	_, err = core.ExecSQL(ctx, r.db, captureMoneyShares, id, string(raw))
	return err
}

func (r refundWrites) Confirm(
	ctx context.Context, id ids.UUID, paid map[ids.TenantID]string, now time.Time,
) error {
	if len(paid) == 0 {
		return nil
	}
	raw, err := json.Marshal(paid)
	if err != nil {
		return err
	}
	var scheduled, matched bool
	query := core.RawSQL(ctx, r.db, confirmMoneyShares, id, string(raw), now, ports.TaskExecuteMoneyRefund)
	err = query.Row().Scan(&scheduled, &matched)
	if err == nil && !matched {
		return moneyrefund.ErrConflict
	}
	if err == nil && scheduled && r.wake != nil {
		r.wake(ports.TaskExecuteMoneyRefund, now)
	}
	return err
}

func (r refundWrites) MarkFact(ctx context.Context, id, digest string, now time.Time) (string, bool, error) {
	count, err := core.ExecSQL(ctx, r.db, markMoneyRefundFact, id, now, digest)
	if err != nil || count == 1 {
		return "", count == 1, err
	}
	var previous string
	err = core.RawSQL(ctx, r.db, readMoneyRefundDigest, id).Row().Scan(&previous)
	return previous, false, err
}

func (r refundWrites) MatchesOrder(ctx context.Context, a moneyrefund.Address) (bool, error) {
	var found int
	row := core.RawSQL(ctx, r.db, selectMoneyRefundAddress, a.PurchaseID, a.TenantID, a.ExternalCheckoutID, a.OrderID)
	err := row.Row().Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (r refundWrites) ForFact(ctx context.Context, f moneyrefund.Fact) (ports.RefundWork, error) {
	row := core.RawSQL(ctx, r.db, lockMoneyShareForFact, f.PurchaseID, f.TenantID, f.Kind, f.BasisID).Row()
	item, err := readMoneyRefundWork(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.RefundWork{}, nil
	}
	return item, err
}

func (r refundWrites) ForOperation(ctx context.Context, id ids.UUID) (ports.RefundWork, error) {
	row := core.RawSQL(ctx, r.db, lockMoneyShareForOperation, id).Row()
	var attempt refundAttemptRow
	item, err := readMoneyRefundWork(row, attempt.targets()...)
	if errors.Is(err, sql.ErrNoRows) {
		return item, moneyrefund.ErrNotFound
	}
	if err == nil {
		item.Attempt, err = attempt.decode()
	}
	return item, err
}

func readMoneyRefundWork(row returnScanner, extra ...any) (ports.RefundWork, error) {
	var item ports.RefundWork
	var share refundShareRow
	var detail refundDetailRow
	targets := append(share.targets(), detail.targets()...)
	if err := row.Scan(append(targets, extra...)...); err != nil {
		return item, err
	}
	var err error
	item.Share, err = share.decode()
	if err != nil {
		return item, err
	}
	item.Operation, err = detail.decode()
	return item, err
}

func decodeOptionalJSON(raw []byte, target any) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, target)
}

func (r refundWrites) SaveShare(ctx context.Context, a moneyrefund.Address, s moneyrefund.Share) error {
	accepted, err := json.Marshal(s.Accepted)
	if err != nil {
		return err
	}
	query := updateMoneyShare
	key := any(s.Version - 1)
	if s.Version == 1 && s.Payment == nil {
		query, key = insertMoneyShare, a.OrderID
	}
	args := []any{
		a.PurchaseID,
		a.TenantID,
		key,
		s.Blocked,
		s.Kind,
		string(accepted),
		s.Assigned.Kopecks(),
		s.Reserved.Kopecks(),
		s.Succeeded.Kopecks(),
		s.Summary.PendingCount,
		s.Summary.PendingKnown.Kopecks(),
		s.Summary.PendingUnknownCount,
		s.Summary.FailedCount,
		s.Summary.FailedKnown.Kopecks(),
		s.Summary.FailedUnknownCount,
		s.Summary.NotRequiredCount,
		s.Summary.UpdatedAt,
	}
	return r.writeOne(ctx, query, args...)
}

func (r refundWrites) SaveOperation(ctx context.Context, o moneyrefund.Operation) error {
	calculation, err := refundCalculationArgs(o.Calculation)
	if err != nil {
		return err
	}
	args := []any{
		o.ID,
		o.State,
		o.Stage,
		o.Version,
		o.NextCheckAt,
		o.UpdatedAt,
		o.Failure,
		o.ReceiptStatus,
		o.SucceededAt,
		o.Attempt,
	}
	args = append(args, calculation...)
	if o.Version != 1 {
		return r.writeOne(ctx, updateMoneyRefund, append(args, o.OriginState())...)
	}
	f := o.Fact
	items, err := json.Marshal(f.Items)
	if err != nil {
		return err
	}
	args = append(
		args,
		f.PurchaseID,
		f.TenantID,
		f.OrderID,
		f.Kind,
		f.BasisID,
		o.Digest,
		o.CreatedAt,
		f.ExternalCheckoutID,
		f.At,
		string(items),
		f.ConfirmedBy,
		f.ConfirmedAt,
		f.OutboundShipmentID,
		f.Carrier,
		o.Source.EventID,
		o.Source.Revision,
	)
	return r.writeOne(ctx, insertMoneyRefund, args...)
}

func refundCalculationArgs(c *moneyrefund.Calculation) ([]any, error) {
	if c == nil {
		return []any{nil, nil, nil, nil, nil}, nil
	}
	ranges, err := json.Marshal(c.Ranges)
	return []any{c.Version, c.Amount.Kopecks(), c.Goods.Kopecks(), c.Outbound.Kopecks(), string(ranges)}, err
}

func (r refundWrites) SaveAttempt(ctx context.Context, id ids.UUID, a moneyrefund.Attempt) error {
	request, err := json.Marshal(a.Request)
	if err != nil {
		return err
	}
	result, err := json.Marshal(a.Result)
	if err != nil {
		return err
	}
	args := []any{
		id,
		a.Number,
		a.Key,
		a.ProviderID,
		a.Digest,
		a.State,
		a.StartedAt,
		a.CheckedAt,
		string(request),
		string(result),
	}
	return r.writeOne(ctx, saveMoneyAttempt, args...)
}

func (r refundWrites) SaveDelivery(
	ctx context.Context, delivery ports.RefundDelivery, resolution ports.TaskResolution,
) error {
	var done bool
	args := []any{
		resolution.ID,
		resolution.Attempts,
		delivery.RefundID,
		delivery.Version,
		delivery.State,
		ports.TaskProjectMoneyRefund,
		resolution.At,
		resolution.NextAt,
		resolution.FailureReason,
		resolution.UnknownFailures,
		resolution.Error,
		delivery.Error,
	}
	if err := core.RawSQL(ctx, r.db, saveMoneyRefundDelivery, args...).Row().Scan(&done); err != nil {
		return err
	}
	if !done {
		return ports.ErrTaskClaimConflict
	}
	if resolution.NextAt != nil && r.wake != nil {
		r.wake(ports.TaskProjectMoneyRefund, *resolution.NextAt)
	}
	return nil
}

func (r refundWrites) RetryCommand(ctx context.Context, id ids.UUID) (ports.RefundCommand, error) {
	var c ports.RefundCommand
	row := core.RawSQL(ctx, r.db, selectMoneyRetry, id).Row()
	err := row.Scan(&c.RefundID, &c.ExpectedVersion, &c.Actor, &c.AcceptedVersion, &c.At)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	c.ID = id
	return c, err
}

func (r refundWrites) SaveRetry(ctx context.Context, c ports.RefundCommand) error {
	return r.writeOne(ctx, insertMoneyRetry, c.ID, c.RefundID, c.ExpectedVersion, c.Actor, c.AcceptedVersion, c.At)
}

func (r refundWrites) writeOne(ctx context.Context, query string, args ...any) error {
	count, err := core.ExecSQL(ctx, r.db, query, args...)
	if err == nil && count != 1 {
		return moneyrefund.ErrConflict
	}
	return err
}
