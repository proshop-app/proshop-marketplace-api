package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const editCatalogItem = `UPDATE catalog_items SET content=$3::jsonb-'barcodes', match_key=NULLIF($4,''),
    version=version+1, updated_at=now(), changed_by=$5, index_revision=index_revision+1,index_pending=true
    WHERE id=$1 AND version=$2 AND state='active'
      AND NOT EXISTS (SELECT FROM catalog_items WHERE merged_into_id=$1 AND merge_pending)`

const mergeCatalogItems = `
WITH locked AS MATERIALIZED (
    SELECT id,version,state FROM catalog_items WHERE id IN ($1,$3) ORDER BY id FOR UPDATE
), valid AS (
    SELECT FROM locked s CROSS JOIN locked t WHERE s.id=$1 AND t.id=$3
        AND s.version=$2 AND t.version=$4 AND s.state='active' AND t.state='active'
        AND NOT EXISTS(SELECT FROM catalog_items WHERE merge_pending AND merged_into_id IN ($1,$3))
), changed AS (
    UPDATE catalog_items i SET state='merged',merged_into_id=$3,merge_pending=true,match_key=NULL,
        version=i.version+1,index_revision=i.index_revision+1,index_pending=true,changed_by=$5,updated_at=now()
        FROM valid WHERE i.id=$1 RETURNING i.id
), redirects AS (
    UPDATE catalog_items i SET merged_into_id=$3 FROM changed c WHERE i.merged_into_id=c.id
), codes AS (
    UPDATE catalog_item_barcodes b SET item_id=$3 FROM changed c WHERE b.item_id=c.id
)
UPDATE catalog_items SET version=version+1,index_revision=index_revision+1,index_pending=true,updated_at=now(),
    changed_by=$5 WHERE id=$3 AND EXISTS(SELECT FROM changed)`

const queueRelinkedOffers = `, queued AS (
    INSERT INTO outbox(kind,tenant_id,dedup_key,payload,next_at,created_at)
    SELECT 'catalog.offer.sync',tenant_id,'catalog.offer.sync:'||tenant_id||'~'||product_id,
        jsonb_build_object('tenantId',tenant_id,'productId',product_id),now(),now() FROM changed
    ON CONFLICT(dedup_key) WHERE attempts=0 DO UPDATE SET next_at=least(outbox.next_at,excluded.next_at)
)`

const detachCatalogOffer = `WITH changed AS (
    UPDATE catalog_products SET item_id=NULL,item_link_source=NULL,item_link_blocked=true,version=version+1
    WHERE item_id=$1 AND tenant_id=$2 AND product_id=$3 AND version=$4 AND NOT deleted
    RETURNING tenant_id,product_id
)` + queueRelinkedOffers + `SELECT EXISTS(SELECT FROM changed), EXISTS(
    SELECT FROM catalog_products WHERE tenant_id=$2 AND product_id=$3 AND item_link_blocked
      AND item_id IS NULL AND version=$4+1 AND NOT deleted)`

const resolveCatalogConflict = `WITH locked AS MATERIALIZED (
    SELECT * FROM catalog_item_conflicts WHERE id=$1 AND version=$2 AND resolved_at IS NULL FOR UPDATE
), target AS (
    SELECT id FROM catalog_items WHERE id=$3 AND state='active' FOR SHARE
), changed AS (
    UPDATE catalog_products p SET item_id=COALESCE($3,p.item_id),item_link_source='operator',version=p.version+1,
        item_link_blocked=($3 IS NULL) FROM locked c WHERE (p.tenant_id,p.product_id)=(c.tenant_id,c.product_id)
        AND p.revision=c.product_revision AND NOT p.deleted AND p.item_id IS NOT NULL
        AND ($3 IS NULL OR EXISTS(SELECT FROM target))
    RETURNING p.tenant_id,p.product_id
)` + queueRelinkedOffers + `
UPDATE catalog_item_conflicts SET resolved_at=now(),updated_at=now(),resolved_by=$4,version=version+1,
    resolution=jsonb_build_object('action',CASE WHEN $3::bigint IS NULL THEN 'detach' ELSE 'attach' END,
        'itemId',$3::bigint::text) WHERE id=$1 AND EXISTS(SELECT FROM changed)`

const moveCatalogItemPage = `WITH work AS MATERIALIZED (
    SELECT id,merged_into_id FROM catalog_items WHERE merge_pending ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED
), page AS MATERIALIZED (
    SELECT p.tenant_id,p.product_id FROM work w JOIN catalog_products p ON p.item_id=w.id
    ORDER BY p.tenant_id,p.product_id LIMIT $1 FOR UPDATE OF p
), changed AS (
    UPDATE catalog_products p SET item_id=w.merged_into_id,item_link_source='operator',version=p.version+1
    FROM work w,page k
    WHERE (p.tenant_id,p.product_id)=(k.tenant_id,k.product_id) AND p.item_id=w.id RETURNING p.tenant_id,p.product_id
)` + queueRelinkedOffers + `
UPDATE catalog_items i SET moved=i.moved+(SELECT count(*) FROM changed),merge_pending=(SELECT count(*)=$1 FROM changed)
FROM work w WHERE i.id=w.id RETURNING (SELECT count(*) FROM changed)`

// EditItem сохраняет новое содержимое при совпадении версии записи.
func (r *OperatorItems) EditItem(ctx context.Context, item catalog.ItemRecord, key, actor string) error {
	body, err := json.Marshal(item.ItemContent)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, editCatalogItem, item.ID, item.Version, body, key, actor)
	var violation *pgconn.PgError
	if errors.As(err, &violation) && violation.Code == "23505" {
		return catalog.ErrItemTaken
	}
	return itemChanged(tag, err)
}

// MergeItems закрепляет цель и ставит исходную запись в очередь переноса.
func (r *OperatorItems) MergeItems(ctx context.Context, source, target catalog.ItemRecord, actor string) error {
	tag, err := r.pool.Exec(ctx, mergeCatalogItems, source.ID, source.Version, target.ID, target.Version, actor)
	return itemChanged(tag, err)
}

// DetachOffer удаляет связь и блокирует её автоматическое восстановление.
func (r *OperatorItems) DetachOffer(ctx context.Context, id int64, key ids.OfferID, version int64) (bool, error) {
	var changed, replayed bool
	err := r.pool.QueryRow(ctx, detachCatalogOffer, id, key.Tenant, key.Product, version).Scan(&changed, &replayed)
	if err == nil && !changed && !replayed {
		return false, catalog.ErrItemStale
	}
	return changed, err
}

// ResolveConflict фиксирует решение оператора и проверяет ревизию предложения.
func (r *OperatorItems) ResolveConflict(
	ctx context.Context, issue catalog.ItemConflict, target *int64, actor string,
) error {
	tag, err := r.pool.Exec(ctx, resolveCatalogConflict, issue.ID, issue.Version, target, actor)
	return itemChanged(tag, err)
}

// MoveMergePage переносит ограниченную пачку предложений и сохраняет прогресс.
func (r *OperatorItems) MoveMergePage(ctx context.Context, limit int) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, moveCatalogItemPage, limit).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return n, err
}

func itemChanged(tag pgconn.CommandTag, err error) error {
	if err == nil && tag.RowsAffected() != 1 {
		return catalog.ErrItemStale
	}
	return err
}
