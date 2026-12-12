package postgres

import (
	"bytes"
	"context"
	"encoding/json"

	"gorm.io/gorm"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	selectReturnGroups = selectOwnedReturnGroup + `
        AND g.tenant_id = ANY($3::text[])
        ORDER BY g.tenant_id`

	insertReturnSubmission = `
        INSERT INTO return_submissions (purchase_id, client_key, digest)
        VALUES ($1, $2, $3)
        ON CONFLICT (purchase_id, client_key) DO NOTHING`

	selectReturnDigest = `
        SELECT digest
        FROM return_submissions
        WHERE purchase_id = $1 AND client_key = $2`

	insertReturnIntents = `
        INSERT INTO marketplace_returns (tenant_id, id, purchase_id, details)
        SELECT intent->'address'->>'tenantId', (intent->'address'->>'id')::uuid, $1, intent->'details'
        FROM jsonb_array_elements($2::jsonb) intent
        ON CONFLICT (tenant_id, id) DO UPDATE
        SET details = EXCLUDED.details
        WHERE marketplace_returns.purchase_id = EXCLUDED.purchase_id`

	applyReturnSnapshot = `
        INSERT INTO marketplace_returns (
            tenant_id, id, purchase_id, snapshot, revision, deadline_at, open_dispute, dispute_changed_at
        )
        SELECT g.tenant_id, $1, g.checkout_id, $2, $3, $4, $5, CASE WHEN $5 THEN clock_timestamp() END
        FROM checkout_groups g
        WHERE g.checkout_id = $6 AND g.tenant_id = $7 AND g.external_checkout_id = $8
          AND g.order_progress->>'OrderID' = $9
        ON CONFLICT (tenant_id, id) DO UPDATE
        SET snapshot = EXCLUDED.snapshot,
            revision = EXCLUDED.revision,
            deadline_at = EXCLUDED.deadline_at,
            open_dispute = EXCLUDED.open_dispute,
            dispute_changed_at = CASE WHEN marketplace_returns.open_dispute <> EXCLUDED.open_dispute
                THEN clock_timestamp() ELSE marketplace_returns.dispute_changed_at END
        WHERE marketplace_returns.purchase_id = EXCLUDED.purchase_id
          AND marketplace_returns.revision < EXCLUDED.revision`
)

type returnWrites struct {
	db *gorm.DB
}

func (r returnWrites) Groups(
	ctx context.Context, buyer, purchase ids.UUID, tenants []ids.TenantID,
) (_ []returns.Address, err error) {
	rows, err := core.RawSQL(ctx, r.db, selectReturnGroups, purchase, buyer, tenants).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { core.KeepRowsCloseError(&err, rows.Close()) }()
	groups := make([]returns.Address, 0, len(tenants))
	for rows.Next() {
		var address returns.Address
		if err := rows.Scan(&address.TenantID, &address.ExternalCheckoutID); err != nil {
			return nil, err
		}
		address.GroupID = string(address.TenantID)
		groups = append(groups, address)
	}
	return groups, rows.Err()
}

func (r returnWrites) Reserve(ctx context.Context, submission ports.ReturnSubmission) error {
	purchase, key, digest := submission.PurchaseID, submission.Key, submission.Digest
	count, err := core.ExecSQL(ctx, r.db, insertReturnSubmission, purchase, key, digest)
	if err != nil {
		return err
	}
	if count == 0 {
		return r.checkDigest(ctx, submission)
	}
	raw, err := json.Marshal(submission.Groups)
	if err != nil {
		return err
	}
	count, err = core.ExecSQL(ctx, r.db, insertReturnIntents, submission.PurchaseID, raw)
	if err == nil && count != int64(len(submission.Groups)) {
		return returns.ErrKeyConflict
	}
	return err
}

func (r returnWrites) checkDigest(ctx context.Context, submission ports.ReturnSubmission) error {
	var digest []byte
	row := core.RawSQL(ctx, r.db, selectReturnDigest, submission.PurchaseID, submission.Key).Row()
	if err := row.Scan(&digest); err != nil {
		return err
	}
	if !bytes.Equal(digest, submission.Digest) {
		return returns.ErrKeyConflict
	}
	return nil
}

func (r returnWrites) Apply(ctx context.Context, purchase ids.UUID, snapshot returns.Snapshot) error {
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	open := snapshot.Dispute != nil && snapshot.Dispute.Status == "open"
	_, err = core.ExecSQL(
		ctx,
		r.db,
		applyReturnSnapshot,
		snapshot.ID,
		raw,
		snapshot.Revision,
		snapshot.DeadlineAt,
		open,
		purchase,
		snapshot.TenantID,
		snapshot.ExternalCheckoutID,
		snapshot.OrderID,
	)
	return err
}
