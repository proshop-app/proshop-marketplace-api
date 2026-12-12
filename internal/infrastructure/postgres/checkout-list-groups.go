package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const selectCheckoutListGroups = `
    SELECT c.id, g.checkout_id IS NOT NULL,
        g.tenant_id, g.external_checkout_id,
        CASE WHEN jsonb_typeof(g.lines) = 'array' THEN COALESCE((
            SELECT jsonb_agg(CASE WHEN jsonb_typeof(line) = 'object' THEN
                line || jsonb_build_object('url', COALESCE(p.url, '')) ELSE line END ORDER BY n)
            FROM jsonb_array_elements(g.lines) WITH ORDINALITY AS items(line, n)
            LEFT JOIN LATERAL (
                SELECT card->>'url' AS url FROM catalog_products
                WHERE tenant_id = g.tenant_id AND product_id = line->>'productId' OFFSET 0
            ) p ON true
        ), '[]') ELSE g.lines END,
        g.goods, g.quote_status, g.quote_reason, g.delivery_cost, g.min_days, g.max_days,
        g.quote_expires_at, g.order_progress, g.tracking, g.next_work_at, g.work_deferred_at IS NOT NULL,
        ` + refundSummaryView + `, ` + buyerRefundView + `
	FROM unnest($1::uuid[], $2::bigint[]) AS selected (id, version)
	JOIN checkouts c ON c.id = selected.id AND c.version = selected.version
	LEFT JOIN LATERAL (
		SELECT * FROM checkout_groups WHERE checkout_id = c.id OFFSET 0
	) g ON true
	LEFT JOIN money_refund_shares s ON s.purchase_id = c.id AND s.tenant_id = g.tenant_id
	    AND s.order_id = g.order_progress->>'OrderID'
	LEFT JOIN money_refunds mr ON mr.purchase_id = c.id AND mr.tenant_id = g.tenant_id
	    AND mr.kind = 'unclaimed' AND mr.basis_id = s.order_id
	ORDER BY c.id, g.tenant_id`

var errCheckoutGroupsMissing = errors.New("группы отсутствуют у сохранённой версии покупки")

// loadedGroups — итог чтения групп страницы: неразобравшиеся покупки и сроки работы.
type loadedGroups struct {
	failed   map[ids.UUID][]checkout.ReadFailure
	nextWork map[ids.UUID]time.Time
	// deferred — у покупки есть группа с отложенной работой: её снимет сохранение.
	deferred map[ids.UUID]bool
}

type checkoutListGroupRow struct {
	refundSummary, unclaimedRefund []byte
	group                          groupRow
	id                             string
	nextWork                       pgtype.Timestamptz
	present                        bool
	deferred                       bool
}

// loadGroups дописывает группы покупкам страницы одним запросом.
func (r *Checkouts) loadGroups(ctx context.Context, states []checkout.State) (_ loadedGroups, err error) {
	loaded := loadedGroups{
		failed:   map[ids.UUID][]checkout.ReadFailure{},
		nextWork: map[ids.UUID]time.Time{},
		deferred: map[ids.UUID]bool{},
	}
	if len(states) == 0 {
		return loaded, nil
	}
	checkoutIDs := make([]string, len(states))
	versions := make([]int64, len(states))
	byID := make(map[ids.UUID]int, len(states))
	for i, state := range states {
		checkoutIDs[i], versions[i] = string(state.ID), state.Version
		byID[state.ID] = i
	}
	rows, err := core.RawSQL(ctx, r.db, selectCheckoutListGroups, checkoutIDs, versions).Rows()
	if err != nil {
		return loadedGroups{}, fmt.Errorf("группы списка покупок: %w", err)
	}
	defer func() { core.KeepRowsCloseError(&err, rows.Close()) }()
	if err := loaded.scan(rows, states, byID); err != nil {
		return loadedGroups{}, err
	}
	loaded.markVersionConflicts(states)
	return loaded, nil
}

func (l loadedGroups) scan(rows *sql.Rows, states []checkout.State, byID map[ids.UUID]int) error {
	for rows.Next() {
		var row checkoutListGroupRow
		if err := row.scan(rows); err != nil {
			return err
		}
		i, found := byID[ids.UUID(row.id)]
		if !found {
			return fmt.Errorf("не прочитан ключ покупки группы %q", row.id)
		}
		l.add(&row, &states[i])
	}
	return rows.Err()
}

// markVersionConflicts различает смену версии и отсутствие групп у той же версии:
// во втором случае LEFT JOIN вернул строку без группы, и scan уже записал ошибку чтения.
func (l loadedGroups) markVersionConflicts(states []checkout.State) {
	for _, state := range states {
		if _, found := l.failed[state.ID]; !found && len(state.Groups) == 0 {
			l.failed[state.ID] = []checkout.ReadFailure{{
				ID:      state.ID,
				BuyerID: state.BuyerID,
				Cause:   checkout.ErrConflict,
			}}
		}
	}
}

func (row *checkoutListGroupRow) scan(rows *sql.Rows) error {
	targets := append([]any{&row.id, &row.present}, row.group.targets()...)
	targets = append(targets, &row.nextWork, &row.deferred, &row.refundSummary, &row.unclaimedRefund)
	if err := rows.Scan(targets...); err != nil {
		return fmt.Errorf("строка группы покупки: %w", err)
	}
	return nil
}

// add связывает группу либо причину повреждения с прочитанной версией покупки.
func (l loadedGroups) add(row *checkoutListGroupRow, state *checkout.State) {
	if row.deferred {
		l.deferred[state.ID] = true
	}
	tenant, group, err := row.decode()
	if err != nil {
		l.failed[state.ID] = append(l.failed[state.ID], checkout.ReadFailure{
			ID:       state.ID,
			BuyerID:  state.BuyerID,
			TenantID: tenant,
			Cause:    err,
			Reason:   checkout.ReadGroup,
		})
		return
	}
	if row.nextWork.Valid {
		l.noteWork(state.ID, row.nextWork.Time)
	}
	state.Groups = append(state.Groups, group)
}

func (row *checkoutListGroupRow) decode() (ids.TenantID, checkout.Group, error) {
	if !row.present {
		return "", checkout.Group{}, errCheckoutGroupsMissing
	}
	group, err := row.group.checkoutGroup()
	err = errors.Join(err, decodeOptionalJSON(row.refundSummary, &group.MoneyRefundSummary))
	err = errors.Join(err, decodeOptionalJSON(row.unclaimedRefund, &group.UnclaimedMoneyRefund))
	if row.nextWork.InfinityModifier != pgtype.Finite {
		err = errors.Join(err, errors.New("бесконечный срок работы группы"))
	}
	return ids.TenantID(*row.group.tenantID), group, err
}

// noteWork запоминает ближайший срок работы групп покупки.
func (l loadedGroups) noteWork(id ids.UUID, next time.Time) {
	if current, found := l.nextWork[id]; !found || next.Before(current) {
		l.nextWork[id] = next
	}
}
