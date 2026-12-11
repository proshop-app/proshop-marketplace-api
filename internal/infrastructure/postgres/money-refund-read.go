package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	moneyRefundPage = `
		SELECT operation - 'calculation' - 'fact' - 'source' AS operation, buyer_view,
		       purchase_id, tenant_id, order_id, kind, basis_id, delivery
		FROM money_refunds
		WHERE true`
	moneyRefundWithTenant = ` AND tenant_id = $1`
	moneyRefundNoTenant   = ` AND $1::text IS NULL`
	moneyRefundWithCursor = ` AND (updated_at,id) < ($2::timestamptz,$3::uuid)`
	moneyRefundNoCursor   = ` AND $2::timestamptz IS NULL AND $3::uuid IS NULL`
	moneyRefundAttention  = `
		AND (state = 'failed' OR stage = 'reconciling'
		    OR (stage IN ('checking_payment','sending','provider_processing','queued')
		        AND coalesce(next_check_at, updated_at) < statement_timestamp() - interval '1 minute'))`
	moneyRefundByState      = ` AND state = $5`
	moneyRefundPageEnd      = ` ORDER BY updated_at DESC,id DESC LIMIT $4`
	selectMoneyRefundDetail = `
		SELECT s.payment, s.confirmed, s.version, s.ledger, o.operation, o.digest, o.delivery, NULL::jsonb
		FROM money_refunds o JOIN money_refund_shares s USING (purchase_id, tenant_id)
		WHERE o.id = $1`
	selectMoneyRefundProjection = `
		SELECT o.purchase_id, o.tenant_id, o.order_id, o.kind, o.basis_id, o.stage, o.version,
		       o.operation->'fact'->>'externalCheckoutId', o.operation->>'failureCode',
		       o.operation->>'receiptStatus', o.buyer_view, o.delivery, s.version, s.confirmed, s.ledger->'summary'
		FROM money_refunds o JOIN money_refund_shares s USING (purchase_id, tenant_id)
		WHERE o.id = $1`

	listMoneyRefundAttempts = `
		SELECT attempt FROM money_refund_attempts
		WHERE refund_id = $1 AND ($2 = 0 OR attempt_no < $2)
		ORDER BY attempt_no DESC LIMIT $3`
)

// RefundQueries читает адресные денежные проекции из PostgreSQL.
type RefundQueries struct {
	pool       *ClassPool
	background *ClassPool
}

// NewRefundQueries разделяет HTTP-чтения и доставку проекций по пулам нагрузки.
func NewRefundQueries(pool, background *ClassPool) *RefundQueries {
	return &RefundQueries{pool: pool, background: background}
}

// List читает страницу операций по курсору и фильтрам.
func (r *RefundQueries) List(ctx context.Context, f ports.RefundFilter) ([]moneyrefund.Operation, error) {
	query, args := refundPageQuery(f)
	rows, err := r.pool.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]moneyrefund.Operation, 0, f.Limit)
	for rows.Next() {
		item, err := readRefundPageItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func refundPageQuery(f ports.RefundFilter) (string, []any) {
	var at, id, tenant any
	query := moneyRefundPage
	if f.Tenant == "" {
		query += moneyRefundNoTenant
	} else {
		query += moneyRefundWithTenant
		tenant = f.Tenant
	}
	if f.Before.IsZero() {
		query += moneyRefundNoCursor
	} else {
		query += moneyRefundWithCursor
		at, id = f.Before, f.ID
	}
	args := []any{tenant, at, id, f.Limit}
	switch f.State {
	case "":
		return query + moneyRefundAttention + moneyRefundPageEnd, args
	case "all":
		return query + moneyRefundPageEnd, args
	default:
		return query + moneyRefundByState + moneyRefundPageEnd, append(args, f.State)
	}
}

func readRefundPageItem(row returnScanner) (moneyrefund.Operation, error) {
	var o moneyrefund.Operation
	var fact moneyrefund.Fact
	var raw, view []byte
	var delivery string
	err := row.Scan(&raw, &view, &fact.PurchaseID, &fact.TenantID, &fact.OrderID, &fact.Kind, &fact.BasisID, &delivery)
	if err != nil {
		return o, err
	}
	if err := json.Unmarshal(raw, &o); err != nil {
		return o, err
	}
	var public moneyrefund.Detail
	if err := json.Unmarshal(view, &public); err != nil {
		return o, err
	}
	o.Fact, o.Delivery = fact, delivery
	if public.Amount != nil && public.Goods != nil && public.Outbound != nil {
		o.Calculation = &moneyrefund.Calculation{
			Goods:    *public.Goods,
			Outbound: *public.Outbound,
			Amount:   *public.Amount,
		}
	}
	return o, nil
}

// Detail возвращает адресную карточку и ограниченную историю попыток.
func (r *RefundQueries) Detail(ctx context.Context, id ids.UUID) (ports.RefundWork, error) {
	item, err := readMoneyRefundWork(r.pool.pool.QueryRow(ctx, selectMoneyRefundDetail, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return item, moneyrefund.ErrNotFound
	}
	return item, err
}

// Attempts читает не больше одной страницы истории попыток.
func (r *RefundQueries) Attempts(ctx context.Context, id ids.UUID, before, limit int) ([]moneyrefund.Attempt, error) {
	rows, err := r.pool.pool.Query(ctx, listMoneyRefundAttempts, id, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]moneyrefund.Attempt, 0, limit)
	for rows.Next() {
		var item moneyrefund.Attempt
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// Projection читает готовые компактные данные для одной доставки продавцу.
func (r *RefundQueries) Projection(ctx context.Context, id ids.UUID) (ports.RefundProjection, error) {
	row := r.background.pool.QueryRow(ctx, selectMoneyRefundProjection, id)
	var result ports.RefundProjection
	var view, summary []byte
	var confirmed bool
	var failure, receipt *string
	a, p := &result.Address, &result.Value
	o := &p.Refund.MoneyRefund
	err := row.Scan(
		&a.PurchaseID,
		&a.TenantID,
		&a.OrderID,
		&p.Refund.Kind,
		&p.Refund.BasisID,
		&o.Stage,
		&o.Version,
		&a.ExternalCheckoutID,
		&failure,
		&receipt,
		&view,
		&result.Delivery,
		&p.GroupVersion,
		&confirmed,
		&summary,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, moneyrefund.ErrNotFound
	}
	if err != nil {
		return result, err
	}
	if err := json.Unmarshal(view, &o.Detail); err != nil {
		return result, err
	}
	if err := json.Unmarshal(summary, &p.Summary); err != nil {
		return result, err
	}
	a.GroupID, p.GroupID = string(a.TenantID), string(a.TenantID)
	p.ExternalCheckoutID = a.ExternalCheckoutID
	if confirmed {
		p.PaymentID = a.PurchaseID
	}
	o.Failure, o.ReceiptStatus = refundString(failure), refundString(receipt)
	return result, nil
}

func refundString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
