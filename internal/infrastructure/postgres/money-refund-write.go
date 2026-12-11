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
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	insertMarketplacePayment = `
		INSERT INTO marketplace_payments (id, currency, mode) VALUES ($1, 'RUB', 'test')
		ON CONFLICT DO NOTHING`
	captureMoneyShares = `
		INSERT INTO money_refund_shares (purchase_id, tenant_id, order_id, payment_id, payment)
		SELECT $1, value->>'tenantId', value->>'orderId', $1, value
		FROM jsonb_array_elements($2::jsonb)
		ORDER BY value->>'tenantId'
		ON CONFLICT (purchase_id, tenant_id) DO NOTHING`
	confirmMoneyShares = `
		WITH candidates AS MATERIALIZED (
			SELECT s.purchase_id, s.tenant_id
			FROM money_refund_shares s JOIN jsonb_each_text($2::jsonb) p ON p.key = s.tenant_id
			WHERE s.purchase_id = $1 AND s.order_id = p.value AND s.payment IS NOT NULL AND NOT s.confirmed
			ORDER BY s.tenant_id
			FOR NO KEY UPDATE OF s
		), confirmed AS (
			UPDATE money_refund_shares s
			SET confirmed = true
			FROM candidates c
			WHERE s.purchase_id = c.purchase_id AND s.tenant_id = c.tenant_id
			RETURNING s.purchase_id, s.tenant_id
		), scheduled AS (
			INSERT INTO outbox (kind, tenant_id, dedup_key, payload, next_at, created_at)
			SELECT $4::text, o.tenant_id, $4 || ':' || o.id, to_jsonb(o.id), $3, $3
			FROM confirmed c JOIN money_refunds o USING (purchase_id, tenant_id)
			WHERE o.state = 'pending' AND (o.stage = 'checking_payment'
			    OR (o.stage = 'reconciling' AND o.operation->>'failureCode' = 'PAYMENT_UNCONFIRMED'))
			ORDER BY o.tenant_id, o.id
			` + mergePendingTasks + `
			RETURNING id
		) SELECT EXISTS (SELECT 1 FROM scheduled)`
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
		SELECT s.payment, s.confirmed, s.version, s.ledger, o.operation, o.digest, o.delivery, NULL::jsonb
		FROM s LEFT JOIN money_refunds o
		ON o.purchase_id = s.purchase_id AND o.tenant_id = s.tenant_id AND o.kind = $3 AND o.basis_id = $4`
	lockMoneyShareForOperation = `
		WITH s AS MATERIALIZED (
			SELECT s.* FROM money_refund_shares s JOIN money_refunds o USING (purchase_id, tenant_id)
			WHERE o.id = $1 FOR NO KEY UPDATE OF s
		)
		SELECT s.payment, s.confirmed, s.version, s.ledger, o.operation, o.digest, o.delivery, a.attempt
		FROM s JOIN money_refunds o USING (purchase_id, tenant_id)
		LEFT JOIN money_refund_attempts a ON a.refund_id = o.id AND a.attempt_no = (o.operation->>'attemptNo')::int
		WHERE o.id = $1 FOR UPDATE OF o`
	insertMoneyShare = `
		INSERT INTO money_refund_shares (purchase_id, tenant_id, order_id, version, ledger)
		VALUES ($1, $2, $3, 1, $4) ON CONFLICT DO NOTHING`
	updateMoneyShare = `
		UPDATE money_refund_shares
		SET version = version + 1,
		    ledger = $4
		WHERE purchase_id = $1 AND tenant_id = $2 AND version = $3`
	insertMoneyRefund = `
		INSERT INTO money_refunds (
			id, purchase_id, tenant_id, order_id, kind, basis_id, digest, state, stage,
			version, next_check_at, updated_at, operation, buyer_view
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) ON CONFLICT DO NOTHING`
	updateMoneyRefund = `
		UPDATE money_refunds
		SET state = $2,
		    stage = $3,
		    version = $4,
		    next_check_at = $5,
		    updated_at = $6,
		    operation = $7,
		    buyer_view = $8,
		    delivery = 'pending',
		    failure_changed_at = CASE WHEN (state = 'failed') <> ($2 = 'failed')
		        THEN clock_timestamp() ELSE failure_changed_at END
		WHERE id = $1 AND version = $4 - 1`
	saveMoneyAttempt = `
		INSERT INTO money_refund_attempts (refund_id, attempt_no, attempt_key, provider_id, attempt)
		VALUES ($1,$2,$3,nullif($4,''),$5)
		ON CONFLICT (refund_id, attempt_no) DO UPDATE
		SET provider_id = EXCLUDED.provider_id,
		    attempt = EXCLUDED.attempt
		WHERE money_refund_attempts.attempt_key = EXCLUDED.attempt_key`
	markMoneyRefundDelivery = `UPDATE money_refunds SET delivery = $3 WHERE id = $1 AND version = $2`
	selectMoneyRetry        = `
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

type storedAttempt struct {
	moneyrefund.Attempt
	Request moneyrefund.CashRequest `json:"request"`
	Result  moneyrefund.CashResult  `json:"result"`
}

func (r refundWrites) Capture(ctx context.Context, id ids.UUID, shares []moneyrefund.Payment) error {
	if len(shares) == 0 {
		return nil
	}
	if _, err := execSQL(ctx, r.db, insertMarketplacePayment, id); err != nil {
		return err
	}
	raw, err := json.Marshal(shares)
	if err != nil {
		return err
	}
	_, err = execSQL(ctx, r.db, captureMoneyShares, id, string(raw))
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
	var scheduled bool
	query := rawSQL(ctx, r.db, confirmMoneyShares, id, string(raw), now, ports.TaskExecuteMoneyRefund)
	err = query.Row().Scan(&scheduled)
	if err == nil && scheduled && r.wake != nil {
		r.wake(ports.TaskExecuteMoneyRefund, now)
	}
	return err
}

func (r refundWrites) MarkFact(ctx context.Context, id, digest string, now time.Time) (string, bool, error) {
	count, err := execSQL(ctx, r.db, markMoneyRefundFact, id, now, digest)
	if err != nil || count == 1 {
		return "", count == 1, err
	}
	var previous string
	err = rawSQL(ctx, r.db, readMoneyRefundDigest, id).Row().Scan(&previous)
	return previous, false, err
}

func (r refundWrites) MatchesOrder(ctx context.Context, a moneyrefund.Address) (bool, error) {
	var found int
	row := rawSQL(ctx, r.db, selectMoneyRefundAddress, a.PurchaseID, a.TenantID, a.ExternalCheckoutID, a.OrderID)
	err := row.Row().Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (r refundWrites) ForFact(ctx context.Context, f moneyrefund.Fact) (ports.RefundWork, error) {
	row := rawSQL(ctx, r.db, lockMoneyShareForFact, f.PurchaseID, f.TenantID, f.Kind, f.BasisID).Row()
	item, err := readMoneyRefundWork(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.RefundWork{}, nil
	}
	return item, err
}

func (r refundWrites) ForOperation(ctx context.Context, id ids.UUID) (ports.RefundWork, error) {
	row := rawSQL(ctx, r.db, lockMoneyShareForOperation, id).Row()
	item, err := readMoneyRefundWork(row)
	if errors.Is(err, sql.ErrNoRows) {
		return item, moneyrefund.ErrNotFound
	}
	return item, err
}

func readMoneyRefundWork(row returnScanner) (ports.RefundWork, error) {
	var item ports.RefundWork
	var payment, ledger, operation, attempt []byte
	var digest, delivery *string
	err := row.Scan(
		&payment,
		&item.Share.Confirmed,
		&item.Share.Version,
		&ledger,
		&operation,
		&digest,
		&delivery,
		&attempt,
	)
	if err != nil {
		return item, err
	}
	if err := json.Unmarshal(ledger, &item.Share); err != nil {
		return item, err
	}
	if err := decodeOptionalJSON(payment, &item.Share.Payment); err != nil {
		return item, err
	}
	if digest == nil {
		return item, nil
	}
	if err := json.Unmarshal(operation, &item.Operation); err != nil {
		return item, err
	}
	item.Operation.Digest, item.Operation.Delivery = *digest, *delivery
	var saved storedAttempt
	if err := decodeOptionalJSON(attempt, &saved); err != nil {
		return item, err
	}
	item.Attempt = saved.Attempt
	item.Attempt.Request, item.Attempt.Result, item.Attempt.Key = saved.Request, saved.Result, saved.Request.AttemptKey
	return item, nil
}

func decodeOptionalJSON(raw []byte, target any) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, target)
}

func (r refundWrites) SaveShare(ctx context.Context, a moneyrefund.Address, s moneyrefund.Share) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if s.Version == 1 && s.Payment == nil {
		return r.writeOne(ctx, insertMoneyShare, a.PurchaseID, a.TenantID, a.OrderID, string(raw))
	}
	return r.writeOne(ctx, updateMoneyShare, a.PurchaseID, a.TenantID, s.Version-1, string(raw))
}

func (r refundWrites) SaveOperation(ctx context.Context, o moneyrefund.Operation) error {
	raw, err := json.Marshal(o)
	if err != nil {
		return err
	}
	public, err := json.Marshal(o.Public())
	if err != nil {
		return err
	}
	if o.Version == 1 {
		f := o.Fact
		args := []any{
			o.ID,
			f.PurchaseID,
			f.TenantID,
			f.OrderID,
			f.Kind,
			f.BasisID,
			o.Digest,
			o.State,
			o.Stage,
			o.Version,
			o.NextCheckAt,
			o.UpdatedAt,
			string(raw),
			string(public),
		}
		return r.writeOne(ctx, insertMoneyRefund, args...)
	}
	args := []any{o.ID, o.State, o.Stage, o.Version, o.NextCheckAt, o.UpdatedAt, string(raw), string(public)}
	return r.writeOne(ctx, updateMoneyRefund, args...)
}

func (r refundWrites) SaveAttempt(ctx context.Context, id ids.UUID, a moneyrefund.Attempt) error {
	raw, err := json.Marshal(storedAttempt{Attempt: a, Request: a.Request, Result: a.Result})
	if err != nil {
		return err
	}
	return r.writeOne(ctx, saveMoneyAttempt, id, a.Number, a.Key, a.ProviderID, string(raw))
}

func (r refundWrites) MarkDelivery(ctx context.Context, id ids.UUID, version int64, state string) error {
	_, err := execSQL(ctx, r.db, markMoneyRefundDelivery, id, version, state)
	return err
}

func (r refundWrites) RetryCommand(ctx context.Context, id ids.UUID) (ports.RefundCommand, error) {
	var c ports.RefundCommand
	row := rawSQL(ctx, r.db, selectMoneyRetry, id).Row()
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
	count, err := execSQL(ctx, r.db, query, args...)
	if err == nil && count != 1 {
		return moneyrefund.ErrConflict
	}
	return err
}
