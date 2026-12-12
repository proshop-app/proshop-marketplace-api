package postgres

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const variantContentCopySQL = `SELECT src.position,COALESCE(p.card->>'description',''),
    COALESCE(p.card->>'image',''),p.card->'assets'
FROM unnest($3::bigint[],$4::text[],$5::text[],$6::bigint[],$7::bigint[])
    AS src(position,tenant_id,product_id,version,taxonomy_version)
JOIN catalog_products p ON p.tenant_id=src.tenant_id AND p.product_id=src.product_id
JOIN catalog_items i ON i.id=p.item_id AND i.state='active'
JOIN taxonomy_head th ON th.singleton AND th.version=src.taxonomy_version
` + visibleOfferJoinsSQL + `
LEFT JOIN shop_directory_changes sd ON sd.tenant_id=p.tenant_id
WHERE p.item_id=$1 AND p.tenant_id<>$2 AND p.version=src.version AND NOT p.deleted
    AND pa.allow_content_copy AND ` + visibleOfferSQL + `
    AND COALESCE(sd.offer_enabled AND sd.offer_active,true)
    AND NOT EXISTS(SELECT FROM marketplace_tenant_deletions x WHERE x.tenant_id=p.tenant_id)`

// CopyableVariants проверяет всю пачку по одному снимку PostgreSQL.
func (r *ItemContentSource) CopyableVariants(
	ctx context.Context, tenant ids.TenantID, item int64, keys []catalogitem.VariantSourceKey,
) (map[int]catalogitem.VariantSourceContent, error) {
	positions := make([]int, 0, len(keys))
	tenants := make([]string, 0, len(keys))
	products := make([]string, 0, len(keys))
	versions := make([]int64, 0, len(keys))
	taxonomyVersions := make([]int64, 0, len(keys))
	for _, key := range keys {
		positions = append(positions, key.Position)
		tenants = append(tenants, key.TenantID)
		products = append(products, key.ProductID)
		versions = append(versions, key.Version)
		taxonomyVersions = append(taxonomyVersions, key.TaxonomyVersion)
	}

	result := make(map[int]catalogitem.VariantSourceContent, len(keys))
	err := r.source.WithConnection(ctx, func(ctx context.Context, db *gorm.DB) error {
		args := []any{item, string(tenant), positions, tenants, products, versions, taxonomyVersions}
		query := core.RawSQL(ctx, db, variantContentCopySQL, args...)
		rows, err := query.Rows()
		if err != nil {
			return errItemContentSource.Wrap(err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var position int
			var description, image string
			var assets []byte
			if err := rows.Scan(&position, &description, &image, &assets); err != nil {
				return errItemContentSource.Wrap(err)
			}
			gallery, err := itemSourceGallery(r.origin, image, assets)
			if err != nil {
				return err
			}
			result[position] = catalogitem.VariantSourceContent{
				Images:      gallery.Images,
				Description: strings.TrimSpace(description),
			}
		}
		if err := rows.Err(); err != nil {
			return errItemContentSource.Wrap(err)
		}
		return nil
	})
	return result, err
}
