package postgres

import (
	"context"
	"database/sql"
	"errors"

	"gorm.io/gorm"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	lockOfferIndexJournal = `SELECT pg_advisory_xact_lock(48271, 83)`
	// SHARE ROW EXCLUSIVE на outbox берём до advisory lock. Писатели ждут
	// окончания транзакции открытия или закрытия журнала.
	lockJournalSources      = `LOCK TABLE outbox IN SHARE ROW EXCLUSIVE MODE`
	rotateOfferIndexJournal = `
		UPDATE offer_index_rebuild SET capture_epoch = CASE WHEN capture_epoch = $2 THEN $3 ELSE capture_epoch END
		WHERE singleton AND generation = $1 AND complete`
	sealOfferIndexJournal = `
		UPDATE offer_index_rebuild SET capture_epoch = $2 WHERE singleton AND generation = $1 AND complete`
	selectOfferIndexJournal = `SELECT tenant_id, product_id FROM offer_index_journal
		WHERE generation = $1 AND epoch = $2 ORDER BY tenant_id, product_id LIMIT $3`
	deleteOfferIndexJournal = `
		DELETE FROM offer_index_journal WHERE generation = $1 AND epoch = $2
		AND (tenant_id, product_id) IN (SELECT * FROM unnest($3::text[], $4::text[]))`
	selectOfferRebuild = `
		SELECT tenant_id, product_id, indexed, skipped, complete, capture_epoch
		FROM offer_index_rebuild WHERE singleton AND generation = $1`
	beginOfferRebuild = `
		INSERT INTO offer_index_rebuild (generation, capture_epoch) VALUES ($1, $2)
		ON CONFLICT (singleton) DO UPDATE SET
			generation = EXCLUDED.generation,
			tenant_id = '',
			product_id = '',
			indexed = 0,
			skipped = 0,
			complete = false,
			capture_epoch = EXCLUDED.capture_epoch`
	saveOfferRebuild = `
		UPDATE offer_index_rebuild SET
			tenant_id = $4,
			product_id = $5,
			indexed = $6,
			skipped = $7,
			complete = $8
		WHERE singleton AND generation = $1 AND (tenant_id, product_id) = ($2, $3) AND NOT complete`

	// Курсор и актуальная версия читаются одним снимком. Версия складывается
	// из тех же ревизий участника и реестра, что входят в версию документа.
	selectTenantIndexProgress = `
		SELECT COALESCE(w.revision, 0), COALESCE(w.target, 0),
			COALESCE(w.product_id, ''), COALESCE(w.complete, true),
			COALESCE(pa.version, 0) + COALESCE(t.version, 0)
		FROM (SELECT $1::text AS id) tenant
		LEFT JOIN offer_index_tenant w ON w.tenant_id = tenant.id
		LEFT JOIN participants pa ON pa.tenant_id = tenant.id
		LEFT JOIN tenants t ON t.tenant_id = tenant.id`
	saveTenantIndexProgress = `
		INSERT INTO offer_index_tenant AS work (tenant_id, revision, target, product_id, complete)
		VALUES ($1, $2::bigint + 1, $3, $4, $5)
		ON CONFLICT (tenant_id) DO UPDATE SET
			revision = EXCLUDED.revision,
			target = EXCLUDED.target,
			product_id = EXCLUDED.product_id,
			complete = EXCLUDED.complete
		WHERE work.revision = $2`
)

type offerIndexWork struct {
	db *gorm.DB
}

func (s *scope) OfferIndexWork() ports.OfferIndexWork {
	return offerIndexWork{db: s.db}
}

func (r offerIndexWork) BeginRebuild(
	ctx context.Context,
	generation string,
) (ports.IndexRebuildProgress, error) {
	p := ports.IndexRebuildProgress{Generation: generation}
	var epoch ports.JournalEpoch
	err := core.RawSQL(ctx, r.db, selectOfferRebuild, generation).Row().Scan(
		&p.After.TenantID,
		&p.After.ProductID,
		&p.Indexed,
		&p.Skipped,
		&p.Complete,
		&epoch,
	)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !p.Complete && epoch == ports.JournalSealed {
		// Незаконченная сборка от старой площадки ещё не открывала захват.
		p = ports.IndexRebuildProgress{Generation: generation}
		// Дожидаемся транзакций, которые ещё поставили задачу без захвата.
		if _, err = core.ExecSQL(ctx, r.db, lockJournalSources); err != nil {
			return p, err
		}
		if _, err = core.ExecSQL(ctx, r.db, lockOfferIndexJournal); err != nil {
			return p, err
		}
		_, err = core.ExecSQL(ctx, r.db, beginOfferRebuild, generation, ports.JournalMain)
	}
	return p, err
}

func (r offerIndexWork) SaveRebuild(ctx context.Context, from, to ports.IndexRebuildProgress) error {
	count, err := core.ExecSQL(
		ctx,
		r.db,
		saveOfferRebuild,
		from.Generation,
		string(from.After.TenantID),
		string(from.After.ProductID),
		string(to.After.TenantID),
		string(to.After.ProductID),
		to.Indexed,
		to.Skipped,
		to.Complete,
	)
	return indexProgressResult(count, err)
}

func (r offerIndexWork) RotateJournal(ctx context.Context, generation string) error {
	return r.moveJournal(ctx, rotateOfferIndexJournal, generation, ports.JournalMain, ports.JournalTail)
}

func (r offerIndexWork) SealRebuild(ctx context.Context, generation string) error {
	if _, err := core.ExecSQL(ctx, r.db, lockJournalSources); err != nil {
		return err
	}
	return r.moveJournal(ctx, sealOfferIndexJournal, generation, ports.JournalSealed)
}

func (r offerIndexWork) moveJournal(ctx context.Context, query, generation string, epochs ...ports.JournalEpoch) error {
	if _, err := core.ExecSQL(ctx, r.db, lockOfferIndexJournal); err != nil {
		return err
	}
	args := []any{generation}
	for _, epoch := range epochs {
		args = append(args, epoch)
	}
	count, err := core.ExecSQL(ctx, r.db, query, args...)
	return indexProgressResult(count, err)
}

func (r offerIndexWork) Journal(
	ctx context.Context,
	generation string,
	epoch ports.JournalEpoch,
	limit int,
) ([]ports.OfferKey, error) {
	rows, err := core.RawSQL(ctx, r.db, selectOfferIndexJournal, generation, epoch, limit).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var keys []ports.OfferKey
	for rows.Next() {
		var key ports.OfferKey
		if err := rows.Scan(&key.TenantID, &key.ProductID); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

func (r offerIndexWork) AcknowledgeJournal(
	ctx context.Context,
	generation string,
	epoch ports.JournalEpoch,
	keys []ports.OfferKey,
) error {
	tenants, products := offerIndexKeyArrays(keys)
	_, err := core.ExecSQL(ctx, r.db, deleteOfferIndexJournal, generation, epoch, tenants, products)
	return err
}

func offerIndexKeyArrays(keys []ports.OfferKey) ([]string, []string) {
	tenants, products := make([]string, len(keys)), make([]string, len(keys))
	for n, key := range keys {
		tenants[n], products[n] = string(key.TenantID), string(key.ProductID)
	}
	return tenants, products
}

func (r offerIndexWork) TenantProgress(
	ctx context.Context,
	tenant ids.TenantID,
) (ports.TenantIndexProgress, int64, error) {
	var p ports.TenantIndexProgress
	var version int64
	err := core.RawSQL(ctx, r.db, selectTenantIndexProgress, string(tenant)).Row().Scan(
		&p.Revision,
		&p.Target,
		&p.After,
		&p.Complete,
		&version,
	)
	return p, version, err
}

func (r offerIndexWork) SaveTenant(ctx context.Context, tenant ids.TenantID, p ports.TenantIndexProgress) error {
	count, err := core.ExecSQL(
		ctx,
		r.db,
		saveTenantIndexProgress,
		string(tenant),
		p.Revision,
		p.Target,
		string(p.After),
		p.Complete,
	)
	return indexProgressResult(count, err)
}

func indexProgressResult(count int64, err error) error {
	if err == nil && count != 1 {
		return ports.ErrOfferIndexProgressConflict
	}
	return err
}
