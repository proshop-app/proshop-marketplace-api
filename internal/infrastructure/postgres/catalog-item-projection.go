package postgres

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"

	"gorm.io/gorm"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
)

const itemContentWithCodes = `(i.content || jsonb_build_object('barcodes',ARRAY(
    SELECT b.gtin FROM catalog_item_barcodes b WHERE b.item_id=i.id ORDER BY b.gtin)))`

const projectionColumns = `
SELECT i.id::text,i.index_revision::text,
    (` + itemContentWithCodes + ` - CASE WHEN brand.id IS NULL THEN ARRAY['brand'] ELSE ARRAY[]::text[] END),
    i.state='merged',
    to_json(ARRAY(SELECT DISTINCT p.tenant_id FROM catalog_products p
        ` + visibleOfferJoinsSQL + `
        LEFT JOIN shop_directory_changes sd ON sd.tenant_id=p.tenant_id
        WHERE p.item_id=i.id AND ` + visibleOfferSQL + ` AND COALESCE(sd.offer_enabled AND sd.offer_active,true)
        AND NOT EXISTS(SELECT FROM marketplace_tenant_deletions x WHERE x.tenant_id=p.tenant_id)
        ORDER BY p.tenant_id)),
    to_json(ARRAY(SELECT r.id::text FROM catalog_items r WHERE r.merged_into_id=i.id ORDER BY r.id)),
    COALESCE(src.tenant_id,''),src.description,COALESCE(src.image,''),src.assets
FROM records i
LEFT JOIN reference.entries brand ON brand.id=(i.content#>>'{brand,id}')::uuid
    AND brand.dictionary_code='brand' AND brand.status='confirmed'
` + itemContentSourceJoin + ` ORDER BY i.id`
const pendingItemDocuments = `WITH records AS MATERIALIZED (
    SELECT * FROM catalog_items WHERE index_pending ORDER BY id LIMIT $1)` + projectionColumns
const pageItemDocuments = `WITH records AS MATERIALIZED (
    SELECT * FROM catalog_items WHERE id>$1 ORDER BY id LIMIT $2)` + projectionColumns
const confirmItemDocuments = `UPDATE catalog_items i SET index_pending=false
    FROM unnest($1::bigint[],$2::bigint[]) v(id,rev) WHERE i.id=v.id AND i.index_revision=v.rev AND i.index_pending`

// ItemProjection читает готовые к публикации ревизии товаров.
type ItemProjection struct {
	source *connectionSource
	origin catalog.ImageStorageOrigin
}

// NewItemProjection соединяет источник документов с их публикацией.
func NewItemProjection(pool *ClassPool, origin catalog.ImageStorageOrigin) *ItemProjection {
	return &ItemProjection{source: newConnectionSource(pool), origin: origin}
}

// PendingItems читает наиболее ранние номера с изменившейся проекцией.
func (r *ItemProjection) PendingItems(ctx context.Context, limit int) ([]ports.ItemDocument, error) {
	return r.documents(ctx, pendingItemDocuments, limit)
}

// ItemPage читает номера после курсора при полной перестройке.
func (r *ItemProjection) ItemPage(ctx context.Context, after int64, limit int) ([]ports.ItemDocument, error) {
	return r.documents(ctx, pageItemDocuments, after, limit)
}

func (r *ItemProjection) documents(ctx context.Context, query string, args ...any) ([]ports.ItemDocument, error) {
	var result []ports.ItemDocument
	err := r.source.withConnection(ctx, func(ctx context.Context, db *gorm.DB) error {
		rows, err := rawSQL(ctx, db, query, args...).Rows()
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			doc, err := readItemDocument(rows, r.origin)
			if err != nil {
				return err
			}
			result = append(result, doc)
		}
		return rows.Err()
	})
	return result, err
}

// ConfirmItems подтверждает доставку только прочитанной ревизии.
func (r *ItemProjection) ConfirmItems(ctx context.Context, docs []ports.ItemDocument) error {
	ids, revs := make([]int64, len(docs)), make([]int64, len(docs))
	for i, doc := range docs {
		var err error
		if ids[i], err = strconv.ParseInt(doc.ItemID, 10, 64); err != nil {
			return err
		}
		if revs[i], err = strconv.ParseInt(doc.Revision, 10, 64); err != nil {
			return err
		}
	}
	return r.source.withConnection(ctx, func(ctx context.Context, db *gorm.DB) error {
		_, err := execSQL(ctx, db, confirmItemDocuments, ids, revs)
		return err
	})
}

func readItemDocument(row rowScanner, origin catalog.ImageStorageOrigin) (ports.ItemDocument, error) {
	var doc ports.ItemDocument
	var content, tenants, merged, assets []byte
	var source, image string
	var description *string
	err := row.Scan(
		&doc.ItemID,
		&doc.Revision,
		&content,
		&doc.Deleted,
		&tenants,
		&merged,
		&source,
		&description,
		&image,
		&assets,
	)
	if err != nil || doc.Deleted {
		return doc, err
	}
	if err := json.Unmarshal(tenants, &doc.TenantIDs); err != nil {
		return doc, err
	}
	if err := json.Unmarshal(merged, &doc.MergedIDs); err != nil {
		return doc, err
	}
	slices.Sort(doc.TenantIDs)
	item := ports.IndexItem{ID: doc.ItemID, SellersCount: len(doc.TenantIDs)}
	if err := json.Unmarshal(content, &item.ItemContent); err != nil {
		return doc, err
	}
	item.Description = description
	item.Images = []string{}
	if source != "" {
		gallery, err := itemSourceGallery(origin, image, assets)
		if err != nil {
			return doc, err
		}
		item.AllowContentCopy = true
		item.ContentSourceTenantID = source
		item.Images = gallery.Images
		if gallery.ImageURL != nil {
			item.ImageURL = gallery.ImageURL
		}
	}
	doc.Item = &item
	return doc, nil
}
