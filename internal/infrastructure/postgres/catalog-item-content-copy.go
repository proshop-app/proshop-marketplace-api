package postgres

import (
	"context"
	"encoding/json"

	"gorm.io/gorm"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

// ItemContentSource читает актуальный источник для проверки записи магазина.
type ItemContentSource struct {
	source *core.ConnectionSource
	origin catalog.ImageStorageOrigin
}

const itemContentSourceJoin = `LEFT JOIN LATERAL (
    SELECT p.tenant_id, NULLIF(btrim(p.card->>'description'),'') AS description,
        p.card->>'image' AS image, p.card->'assets' AS assets
    FROM catalog_products p ` + visibleOfferJoinsSQL + `
    LEFT JOIN shop_directory_changes sd ON sd.tenant_id=p.tenant_id
    WHERE p.item_id=i.id AND NOT p.deleted AND pa.allow_content_copy AND ` + visibleOfferSQL + `
      AND COALESCE(sd.offer_enabled AND sd.offer_active,true)
      AND NOT EXISTS(SELECT FROM marketplace_tenant_deletions x WHERE x.tenant_id=p.tenant_id)
    ORDER BY (p.item_link_source='created') DESC, p.tenant_id, p.product_id
    LIMIT 1
) src ON i.state='active'`

const itemContentSourceGallerySQL = `SELECT COALESCE(src.image,''),src.assets
    FROM catalog_items i ` + itemContentSourceJoin + ` WHERE i.id=$1 AND src.tenant_id IS NOT NULL`

const refreshItemPermissionsSQL = `WITH job AS MATERIALIZED (
    SELECT tenant_id,after_item_id FROM catalog_item_permission_refresh
    ORDER BY queued_at,tenant_id LIMIT 1 FOR UPDATE SKIP LOCKED
), page AS MATERIALIZED (
    SELECT items.item_id FROM job j CROSS JOIN LATERAL (
        SELECT DISTINCT p.item_id FROM catalog_products p
        WHERE p.tenant_id=j.tenant_id AND p.item_id>j.after_item_id AND NOT p.deleted
        ORDER BY p.item_id LIMIT $1
    ) items
), marked AS (
    UPDATE catalog_items i SET index_pending=true,index_revision=index_revision+1
    FROM page p WHERE i.id=p.item_id AND i.state='active'
), progress AS (
    SELECT count(*) AS size,max(item_id) AS last FROM page
), completed AS (
    DELETE FROM catalog_item_permission_refresh q USING job j,progress p
    WHERE q.tenant_id=j.tenant_id AND p.size<$1
)
UPDATE catalog_item_permission_refresh q SET after_item_id=p.last,queued_at=now()
FROM job j,progress p WHERE q.tenant_id=j.tenant_id AND p.size=$1`

var errItemContentSource = errs.New(errs.Unavailable, "catalog.item_content_source", "источник фото товара недоступен")
var errItemPermissionRefresh = errs.New(
	errs.Unavailable,
	"catalog.item_permission_refresh",
	"обновление разрешений товаров недоступно",
)

// RefreshItemPermissions помечает одну страницу номеров изменившегося магазина.
func (r *ItemProjection) RefreshItemPermissions(ctx context.Context, limit int) error {
	return r.source.WithConnection(ctx, func(ctx context.Context, db *gorm.DB) error {
		if _, err := core.ExecSQL(ctx, db, refreshItemPermissionsSQL, limit); err != nil {
			return errItemPermissionRefresh.Wrap(err)
		}
		return nil
	})
}

// NewItemContentSource подключает пул записи, из которого проверяется разрешение.
func NewItemContentSource(pool *core.ClassPool, origin catalog.ImageStorageOrigin) *ItemContentSource {
	return &ItemContentSource{source: core.NewConnectionSource(pool), origin: origin}
}

// CopyableImages читает галерею того же разрешившего магазина, что выбирает проекция.
func (r *ItemContentSource) CopyableImages(ctx context.Context, id int64) ([]string, error) {
	var images []string
	err := r.source.WithConnection(ctx, func(ctx context.Context, db *gorm.DB) error {
		var image string
		var assets []byte
		err := core.RawSQL(ctx, db, itemContentSourceGallerySQL, id).Row().Scan(&image, &assets)
		if core.NotFound(err) {
			return nil
		}
		if err != nil {
			return errItemContentSource.Wrap(err)
		}
		gallery, err := itemSourceGallery(r.origin, image, assets)
		images = gallery.Images
		return err
	})
	return images, err
}

func itemSourceGallery(origin catalog.ImageStorageOrigin, image string, raw []byte) (catalog.ItemGallery, error) {
	var assets []string
	if len(raw) != 0 {
		if err := json.Unmarshal(raw, &assets); err != nil {
			return catalog.ItemGallery{}, errItemContentSource.Wrap(err)
		}
	}
	return origin.Gallery(image, assets), nil
}
