package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	openTenants      = `SELECT * FROM marketplace_open_tenants($1::text[], true)`
	beginTenantPurge = `
		WITH locked AS MATERIALIZED (SELECT pg_advisory_xact_lock(hashtextextended($1, 83)))
		INSERT INTO marketplace_tenant_deletions (tenant_id) SELECT $1 FROM locked
		ON CONFLICT DO NOTHING`
	lockPurgeCursor = `SELECT step, product_id, index_done, complete
		FROM marketplace_tenant_deletions WHERE tenant_id = $1 FOR UPDATE`
	// Курсор '~tile~' отделяет обход адресов SKU от обхода документов плиток.
	purgeIndexProducts = `SELECT to_jsonb(CASE WHEN left(d.product_id, 6) = '~tile~' THEN ARRAY(
    SELECT '~tile~' || key FROM (
      (SELECT p.tile_key AS key FROM catalog_products p
       WHERE p.tenant_id = d.tenant_id AND p.tile_key > substr(d.product_id, 7)
       GROUP BY p.tile_key ORDER BY p.tile_key LIMIT $3)
      UNION
      (SELECT x.tile_key FROM catalog_tile_departures x
       WHERE x.tenant_id = d.tenant_id AND x.tile_key > substr(d.product_id, 7)
       ORDER BY x.tile_key LIMIT $3)
    ) tiles ORDER BY key LIMIT $3
  ) ELSE (ARRAY(
    SELECT p.product_id FROM catalog_products p
    WHERE p.tenant_id = d.tenant_id AND p.product_id > d.product_id
    ORDER BY p.product_id LIMIT $3
  ) || ARRAY['~tile~'])[1:$3] END)
 FROM marketplace_tenant_deletions d
 WHERE d.tenant_id = $1 AND d.step = $2 AND NOT d.index_done`
	setPurgeTenant     = `SELECT set_config('marketplace.purge_tenant', $1, true)`
	advancePurgeCursor = `UPDATE marketplace_tenant_deletions
		SET step = $2,
			product_id = $3,
			index_done = $4,
			complete = $5,
			updated_at = CASE WHEN $4 THEN clock_timestamp() ELSE updated_at END
		WHERE tenant_id = $1`
	finishTenantPurge = `
		WITH participant AS (DELETE FROM participants WHERE tenant_id = $1)
		DELETE FROM tenants WHERE tenant_id = $1`
	deletePurgeCacheVersion = `DELETE FROM store_card_cache_versions WHERE tenant_id = $1`

	// Удалённый префикс служит курсором для таблиц без общего product_id.
	purgePageCTE = `%s AS (
		DELETE FROM %s WHERE ctid = ANY(ARRAY(%s)) RETURNING 1
	)`
	purgeTableKeys  = `SELECT ctid FROM %s WHERE tenant_id = $1 %s ORDER BY %s LIMIT $2 FOR UPDATE`
	purgeParentKeys = `SELECT ctid FROM (
		SELECT ctid, id FROM %s WHERE tenant_id = $1 ORDER BY id LIMIT $2 FOR UPDATE
	) parent WHERE true %s`
	purgeChildKeys = `
		SELECT items.ctid
		FROM (SELECT id FROM %s WHERE tenant_id = $1 ORDER BY id LIMIT $2) parent
		CROSS JOIN LATERAL (SELECT ctid FROM %s WHERE %s = parent.id LIMIT $2 FOR UPDATE) items LIMIT $2`
	purgeCaseTail  = `AND NOT EXISTS (SELECT 1 FROM moderation_decisions WHERE case_id = parent.id)`
	purgeReadyTask = `AND marketplace_store_task(kind)
		AND (attempts = 0 OR failed_at IS NOT NULL OR next_at <= statement_timestamp())`
	purgeResume = ` SELECT CASE WHEN (%s) > 0 THEN statement_timestamp() ELSE (
		SELECT next_at FROM outbox WHERE tenant_id = $1 AND marketplace_store_task(kind)
		ORDER BY next_at, id LIMIT 1
	) END`
	purgeCampaignTail = `
		AND NOT EXISTS (SELECT 1 FROM promotion_views WHERE campaign_id = parent.id)
		AND NOT EXISTS (SELECT 1 FROM promotion_counters WHERE campaign_id = parent.id)
		AND NOT EXISTS (SELECT 1 FROM promotion_decisions WHERE campaign_id = parent.id)`
)

var purgeTenantRows = tenantDeleteQuery()

type tenantPurge struct {
	connection *core.Connection
}

type tenantPurgeTable struct {
	name  string
	order string
	where string
}

type tenantPurgeChild struct {
	name   string
	parent string
	key    string
}

// Available проверяет, какие магазины ещё принимают изменения.
func (r tenantPurge) Available(ctx context.Context, tenants []ids.TenantID) (map[ids.TenantID]bool, error) {
	return readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: openTenants, args: []any{tenants}},
		func(rows core.Rows) (map[ids.TenantID]bool, error) {
			available := make(map[ids.TenantID]bool, len(tenants))
			for rows.Next() {
				var tenant ids.TenantID
				if err := rows.Scan(&tenant); err != nil {
					return nil, err
				}
				available[tenant] = true
			}
			return available, nil
		},
	)
}

// Begin записывает начало удаления магазина.
func (r tenantPurge) Begin(ctx context.Context, tenant ids.TenantID) (bool, error) {
	count, err := r.connection.ExecNative(ctx, beginTenantPurge, tenant)
	return count > 0, err
}

// LockCursor блокирует позицию удаления до конца транзакции.
func (r tenantPurge) LockCursor(ctx context.Context, tenant ids.TenantID) (ports.TenantPurgeCursor, error) {
	var cursor ports.TenantPurgeCursor
	err := r.connection.ScanNative(
		ctx,
		lockPurgeCursor,
		[]any{tenant},
		&cursor.Step,
		&cursor.Product,
		&cursor.IndexDone,
		&cursor.Complete,
	)
	return cursor, err
}

// IndexPage читает следующую страницу удаляемых позиций индекса.
func (r tenantPurge) IndexPage(
	ctx context.Context, tenant ids.TenantID, step int64, limit int,
) ([]ids.ProductID, bool, error) {
	var encoded []byte
	err := r.connection.ScanNative(ctx, purgeIndexProducts, []any{tenant, step, limit}, &encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var products []ids.ProductID
	err = json.Unmarshal(encoded, &products)
	return products, err == nil, err
}

// DeletePage удаляет страницу данных магазина.
func (r tenantPurge) DeletePage(ctx context.Context, tenant ids.TenantID, limit int) (time.Time, error) {
	if _, err := r.connection.ExecNative(ctx, setPurgeTenant, tenant); err != nil {
		return time.Time{}, err
	}
	var resume sql.NullTime
	err := r.connection.ScanNative(ctx, purgeTenantRows, []any{tenant, limit}, &resume)
	return resume.Time, err
}

// Finish записывает завершение удаления и чистит версию карточки.
func (r tenantPurge) Finish(ctx context.Context, tenant ids.TenantID) error {
	if _, err := r.connection.ExecNative(ctx, finishTenantPurge, tenant); err != nil {
		return err
	}
	_, err := r.connection.ExecNative(ctx, deletePurgeCacheVersion, tenant)
	return err
}

// Advance сохраняет позицию для продолжения удаления.
func (r tenantPurge) Advance(ctx context.Context, tenant ids.TenantID, cursor ports.TenantPurgeCursor) error {
	_, err := r.connection.ExecNative(
		ctx,
		advancePurgeCursor,
		tenant,
		cursor.Step,
		cursor.Product,
		cursor.IndexDone,
		cursor.Complete,
	)
	return err
}

func tenantDeleteQuery() string {
	tables := []tenantPurgeTable{
		{name: "catalog_products", order: "product_id"},
		{name: "offers", order: "product_id"},
		{name: "store_summary_products", order: "product_id"},
		{name: "store_summary_counts", order: "category, kind"},
		{name: "store_summary_changes", order: "batch_no, id", where: " AND batch_no IS NOT NULL"},
		{name: "catalog_item_conflicts", order: "id"},
		{name: "store_summary_change_heads", order: "tenant_id"},
		{name: "store_summary_change_cursor", order: "tenant_id"},
		{name: "store_summary_ratings", order: "tenant_id"},
		{name: "store_card_categories", order: "tenant_id"},
		{name: "participant_decisions", order: "at DESC"},
		{name: "moderation_verdicts", order: "product_id"},
		{name: "moderation_idempotency", order: "key_hash"},
		{name: "moderation_verdict_log", order: "product_id, at DESC, id DESC"},

		{name: "taxonomy_revalidation_failures", order: "product_id"},
		{name: "offer_index_tenant", order: "tenant_id"},
		{name: "catalog_tile_departures", order: "tile_key"},
		{name: "outbox", order: "next_at, id", where: purgeReadyTask},
		{name: "buyer_shop_subscriptions", order: "tenant_id"},
	}
	children := []tenantPurgeChild{
		{name: "moderation_decisions", parent: "moderation_cases", key: "case_id"},
		{name: "promotion_views", parent: "promotion_campaigns", key: "campaign_id"},
		{name: "promotion_counters", parent: "promotion_campaigns", key: "campaign_id"},
		{name: "promotion_decisions", parent: "promotion_campaigns", key: "campaign_id"},
	}
	ctes := make([]string, 0, len(tables)+len(children)+2)
	counts := make([]string, 0, len(ctes))
	add := func(table, keys string) {
		name := "purged_" + table
		ctes = append(ctes, fmt.Sprintf(purgePageCTE, name, table, keys))
		counts = append(counts, "(SELECT count(*) FROM "+name+")")
	}
	for _, table := range tables {
		add(table.name, fmt.Sprintf(purgeTableKeys, table.name, table.where, table.order))
	}
	for _, child := range children {
		add(child.name, fmt.Sprintf(purgeChildKeys, child.parent, child.name, child.key))
	}
	add("moderation_cases", fmt.Sprintf(purgeParentKeys, "moderation_cases", purgeCaseTail))
	add("promotion_campaigns", fmt.Sprintf(purgeParentKeys, "promotion_campaigns", purgeCampaignTail))
	return "WITH " + strings.Join(ctes, ",\n") + fmt.Sprintf(purgeResume, strings.Join(counts, " + "))
}
