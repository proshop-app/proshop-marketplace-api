package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	returnFields    = `r.purchase_id, r.snapshot, r.details`
	joinBuyerRefund = `
        LEFT JOIN money_refunds mr ON mr.purchase_id = c.id AND mr.tenant_id = r.tenant_id
          AND mr.kind = 'receipt' AND mr.basis_id = r.id::text AND mr.order_id = r.snapshot->>'orderId'`
	buyerReturnPage = `
        SELECT c.id, r.snapshot, r.details, ` + buyerRefundView + `
        FROM checkouts c
        LEFT JOIN LATERAL (
            SELECT snapshot, details, deadline_at, id, tenant_id
            FROM marketplace_returns
            WHERE purchase_id = c.id AND deadline_at IS NOT NULL`
	buyerReturnPageEnd = `
            ORDER BY deadline_at, id, tenant_id LIMIT $3
        ) r ON true` + joinBuyerRefund + `
        WHERE c.id = $1 AND c.buyer_id = $2
        ORDER BY r.deadline_at, r.id, r.tenant_id`
	firstBuyerReturnPage = buyerReturnPage + buyerReturnPageEnd
	nextBuyerReturnPage  = buyerReturnPage + `
            AND (deadline_at, id, tenant_id) > ($4, $5, $6)` + buyerReturnPageEnd

	disputePage      = `SELECT ` + returnFields + `, NULL::jsonb FROM marketplace_returns r WHERE r.open_dispute`
	disputePageEnd   = ` ORDER BY r.deadline_at, r.id, r.tenant_id LIMIT $1`
	firstDisputePage = disputePage + disputePageEnd
	nextDisputePage  = disputePage + ` AND (r.deadline_at, r.id, r.tenant_id) > ($2, $3, $4)` + disputePageEnd

	selectOwnedReturnGroup = `
        SELECT g.tenant_id, g.external_checkout_id
        FROM checkouts c
        JOIN checkout_groups g ON g.checkout_id = c.id
        WHERE c.id = $1 AND c.buyer_id = $2
          AND coalesce(g.order_progress->>'OrderID', '') <> ''
          AND g.order_progress->>'Abandoned' IS DISTINCT FROM 'true'`
	selectBuyerReturnGroup = selectOwnedReturnGroup + ` AND g.tenant_id = $3`

	selectBuyerReturn = `
        SELECT ` + returnFields + `, ` + buyerRefundView + `
        FROM marketplace_returns r
        JOIN checkouts c ON c.id = r.purchase_id` + joinBuyerRefund + `
        WHERE r.tenant_id = $1 AND r.id = $2 AND c.id = $3 AND c.buyer_id = $4 AND r.revision > 0`
	selectReturnDispute = `
        SELECT ` + returnFields + `, NULL::jsonb
        FROM marketplace_returns r
        WHERE r.tenant_id = $1 AND r.id = $2 AND r.snapshot->'dispute' IS NOT NULL`
)

// ReturnQueries читает проекцию из пула класса READ.
type ReturnQueries struct {
	pool *core.ClassPool
}

type returnScanner interface {
	Scan(...any) error
}

// NewReturnQueries хранит пул, выделенный для чтения.
func NewReturnQueries(pool *core.ClassPool) *ReturnQueries {
	return &ReturnQueries{pool: pool}
}

// BuyerGroup читает одну группу с созданным заказом у владельца покупки.
func (r *ReturnQueries) BuyerGroup(
	ctx context.Context, buyer, purchase ids.UUID, tenant ids.TenantID,
) (returns.Address, error) {
	var address returns.Address
	row := r.pool.Native().QueryRow(ctx, selectBuyerReturnGroup, purchase, buyer, tenant)
	if err := row.Scan(&address.TenantID, &address.ExternalCheckoutID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return returns.Address{}, returns.ErrNotFound
		}
		return returns.Address{}, err
	}
	address.GroupID = string(address.TenantID)
	return address, nil
}

// BuyerReturns читает страницу заявок только у владельца покупки.
func (r *ReturnQueries) BuyerReturns(
	ctx context.Context, buyer, purchase ids.UUID, cursor returns.Cursor, limit int,
) ([]returns.Record, error) {
	query, args := firstBuyerReturnPage, []any{purchase, buyer, limit}
	if !cursor.Deadline.IsZero() {
		query, args = nextBuyerReturnPage, append(args, cursor.Deadline, cursor.ID, cursor.TenantID)
	}
	items, err := r.page(ctx, query, args)
	if err == nil && items == nil {
		return nil, returns.ErrNotFound
	}
	return items, err
}

// BuyerReturn читает заявку по ключу и проверяет владельца.
func (r *ReturnQueries) BuyerReturn(
	ctx context.Context, buyer, purchase ids.UUID, tenant ids.TenantID, id ids.UUID,
) (returns.Record, error) {
	return readReturn(r.pool.Native().QueryRow(ctx, selectBuyerReturn, tenant, id, purchase, buyer))
}

// Disputes выбирает страницу по индексу открытых споров.
func (r *ReturnQueries) Disputes(ctx context.Context, cursor returns.Cursor, limit int) ([]returns.Record, error) {
	query, args := firstDisputePage, []any{limit}
	if !cursor.Deadline.IsZero() {
		query, args = nextDisputePage, append(args, cursor.Deadline, cursor.ID, cursor.TenantID)
	}
	return r.page(ctx, query, args)
}

// Dispute читает заявку, у которой есть спор.
func (r *ReturnQueries) Dispute(ctx context.Context, tenant ids.TenantID, id ids.UUID) (returns.Record, error) {
	return readReturn(r.pool.Native().QueryRow(ctx, selectReturnDispute, tenant, id))
}

func (r *ReturnQueries) page(ctx context.Context, query string, args []any) ([]returns.Record, error) {
	rows, err := r.pool.Native().Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []returns.Record
	for rows.Next() {
		record, err := readReturn(rows)
		if err != nil {
			return nil, err
		}
		if record.ID == "" {
			// LEFT JOIN оставляет строку покупки, даже если заявок на странице нет.
			return []returns.Record{}, rows.Err()
		}
		items = append(items, record)
	}
	return items, rows.Err()
}

func readReturn(row returnScanner) (returns.Record, error) {
	var record returns.Record
	var snapshot, details, refund []byte
	var purchase string
	err := row.Scan(&purchase, &snapshot, &details, &refund)
	if errors.Is(err, pgx.ErrNoRows) {
		return record, returns.ErrNotFound
	}
	if err != nil || snapshot == nil {
		return record, err
	}
	var state returns.Snapshot
	if err := json.Unmarshal(snapshot, &state); err != nil {
		return record, err
	}
	var submission returns.Details
	if err := json.Unmarshal(details, &submission); err != nil {
		return record, err
	}
	record = state.WithDetails(ids.UUID(purchase), submission)
	err = decodeOptionalJSON(refund, &record.MoneyRefund)
	return record, err
}
