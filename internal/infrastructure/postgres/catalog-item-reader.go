package postgres

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
)

const itemRecordColumns = `SELECT i.id,` + itemContentWithCodes + `,
    i.state,i.version,i.identity_root,i.brand_key,i.merged_into_id,
    i.created_at,i.updated_at,i.merge_pending,i.moved,
    (SELECT count(DISTINCT p.tenant_id) FROM catalog_products p ` + visibleOfferJoinsSQL + `
    LEFT JOIN shop_directory_changes sd ON sd.tenant_id=p.tenant_id
    WHERE p.item_id=i.id AND ` + visibleOfferSQL + ` AND COALESCE(sd.offer_enabled AND sd.offer_active,true)
      AND NOT EXISTS(SELECT FROM marketplace_tenant_deletions x WHERE x.tenant_id=p.tenant_id))
    FROM catalog_items i `

const (
	itemRecordByID = itemRecordColumns + `WHERE i.id=$1`
	itemPageWhere  = `WHERE i.state=$1 AND ($2='' OR i.content->>'categoryId'=$2) `
	itemPageByID   = itemRecordColumns + itemPageWhere + `AND i.id>$3 AND ($5::bigint=0 OR i.id=$5)
        ORDER BY i.id LIMIT $4`
	itemPageByName = itemRecordColumns + itemPageWhere + `AND (i.name_key,i.id)>
        (COALESCE((SELECT name_key FROM catalog_items WHERE id=$3),''),$3)
        AND starts_with(i.name_key,$5) ORDER BY i.name_key,i.id LIMIT $4`
	itemOfferPage = `SELECT o.tenant_id IS NOT NULL,COALESCE(o.tenant_id,''),COALESCE(o.product_id,''),
        COALESCE(o.shop,''),COALESCE(o.name,''),COALESCE(o.source,''),COALESCE(o.version,0),COALESCE(o.visible,false)
        FROM catalog_items i LEFT JOIN LATERAL (
            SELECT p.tenant_id,p.product_id,pa.name AS shop,p.card->>'name' AS name,p.item_link_source AS source,
                p.version,(` + visibleOfferSQL + `) AND COALESCE(sd.offer_enabled AND sd.offer_active,true) AS visible
            FROM catalog_products p LEFT JOIN participants pa USING (tenant_id) LEFT JOIN tenants t USING (tenant_id)
            LEFT JOIN moderation_verdicts mv USING (tenant_id,product_id)
            LEFT JOIN shop_directory_changes sd USING (tenant_id)
            WHERE p.item_id=i.id AND NOT p.deleted AND (p.tenant_id,p.product_id)>($2,$3)
            ORDER BY p.tenant_id,p.product_id LIMIT $4) o ON true
        WHERE i.id=$1 ORDER BY o.tenant_id,o.product_id`
	conflictColumns = `SELECT id,tenant_id,product_id,product_revision,requested_item_id,reason,version,evidence,
        created_at,updated_at,resolved_at,resolved_by,COALESCE(resolution->>'action',''),resolution->>'itemId'
        FROM catalog_item_conflicts `
	conflictByID = conflictColumns + `WHERE id=$1`
	conflictPage = conflictColumns + `WHERE (resolved_at IS NULL)=$1 AND id>$2 ORDER BY id LIMIT $3`
)

// OperatorItems читает и изменяет записи для сценариев оператора.
type OperatorItems struct{ pool *pgxpool.Pool }

// NewOperatorItems использует пул запросов оператора.
func NewOperatorItems(pool *core.ClassPool) *OperatorItems {
	return &OperatorItems{pool: pool.Native()}
}

// Item читает запись и число видимых магазинов по номеру.
func (r *OperatorItems) Item(ctx context.Context, id int64) (catalog.ItemRecord, error) {
	return readItemRecord(r.pool.QueryRow(ctx, itemRecordByID, id))
}

func readItemRecord(row pgx.Row) (catalog.ItemRecord, error) {
	var i catalog.ItemRecord
	var data []byte
	err := row.Scan(
		&i.ID,
		&data,
		&i.State,
		&i.Version,
		&i.Root,
		&i.BrandKey,
		&i.Target,
		&i.Created,
		&i.Updated,
		&i.Pending,
		&i.Moved,
		&i.Sellers,
	)
	if core.NotFound(err) {
		return i, catalog.ErrItemMissing
	}
	if err == nil {
		err = json.Unmarshal(data, &i.ItemContent)
	}
	return i, err
}

// Items выбирает страницу записей по фильтру оператора.
func (r *OperatorItems) Items(ctx context.Context, q catalogitem.Page) ([]catalog.ItemRecord, error) {
	query := itemPageByID
	args := []any{q.State, q.Category, q.After, q.Limit + 1}
	if q.NamePrefix == "" {
		args = append(args, q.ItemID)
	} else {
		query = itemPageByName
		args = append(args, q.NamePrefix)
	}
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []catalog.ItemRecord
	for rows.Next() {
		i, err := readItemRecord(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, i)
	}
	return records, rows.Err()
}

// Offers читает предложения записи после последнего SKU страницы.
func (r *OperatorItems) Offers(ctx context.Context, id int64, q catalogitem.Page) ([]catalog.LinkedOffer, error) {
	rows, err := r.pool.Query(ctx, itemOfferPage, id, q.AfterOffer.Tenant, q.AfterOffer.Product, q.Limit+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var offers []catalog.LinkedOffer
	var itemExists bool
	for rows.Next() {
		itemExists = true
		var o catalog.LinkedOffer
		var found bool
		if err := rows.Scan(
			&found,
			&o.Key.Tenant,
			&o.Key.Product,
			&o.Shop,
			&o.Name,
			&o.Source,
			&o.Version,
			&o.Visible,
		); err != nil {
			return nil, err
		}
		if found {
			offers = append(offers, o)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !itemExists {
		return nil, catalog.ErrItemMissing
	}
	return offers, nil
}

// Conflict читает одно противоречие вместе с результатом разбора.
func (r *OperatorItems) Conflict(ctx context.Context, id int64) (catalog.ItemConflict, error) {
	return readItemConflict(r.pool.QueryRow(ctx, conflictByID, id))
}

// Conflicts выбирает страницу открытых или завершённых противоречий.
func (r *OperatorItems) Conflicts(ctx context.Context, q catalogitem.Page) ([]catalog.ItemConflict, error) {
	rows, err := r.pool.Query(ctx, conflictPage, q.State == "open", q.After, q.Limit+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var conflicts []catalog.ItemConflict
	for rows.Next() {
		i, err := readItemConflict(rows)
		if err != nil {
			return nil, err
		}
		conflicts = append(conflicts, i)
	}
	return conflicts, rows.Err()
}

func readItemConflict(row pgx.Row) (catalog.ItemConflict, error) {
	var i catalog.ItemConflict
	var evidence []byte
	err := row.Scan(
		&i.ID,
		&i.Key.Tenant,
		&i.Key.Product,
		&i.Revision,
		&i.Requested,
		&i.Reason,
		&i.Version,
		&evidence,
		&i.Created,
		&i.Updated,
		&i.Resolved,
		&i.Operator,
		&i.Action,
		&i.Target,
	)
	if core.NotFound(err) {
		return i, catalog.ErrItemMissing
	}
	if err == nil {
		err = json.Unmarshal(evidence, &i.Evidence)
	}
	return i, err
}
