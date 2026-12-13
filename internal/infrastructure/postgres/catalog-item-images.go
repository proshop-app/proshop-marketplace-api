package postgres

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Галерея заполняется заново, если она пуста или хранит адреса вместо ключей оригиналов:
// прежняя запись раскрывала ключи в адрес бакета, а в записи площадки живут только ключи.
const missingItemGallery = `i.state='active' AND (i.content->'images'='[]'::jsonb OR EXISTS (
    SELECT FROM jsonb_array_elements_text(i.content->'images') g(image) WHERE g.image LIKE '%://%'))`

// Предел применяется до проверки связи: даже страница без создателей имеет ограниченную стоимость и курсор.
const itemImageSourcesSQL = `WITH page AS MATERIALIZED (
    SELECT tenant_id, product_id, item_id, item_link_source, deleted, card
    FROM catalog_products WHERE (tenant_id, product_id)>($1,$2)
    ORDER BY tenant_id, product_id LIMIT $3
)
SELECT p.tenant_id,p.product_id,i.id,
    CASE WHEN i.id IS NOT NULL THEN p.card->>'image' END,
    CASE WHEN i.id IS NOT NULL THEN p.card->'assets' END
FROM page p LEFT JOIN LATERAL (
    SELECT i.id FROM catalog_items i WHERE i.id=p.item_id AND p.item_link_source='created'
        AND NOT p.deleted AND ` + missingItemGallery + ` LIMIT 1
) i ON true
ORDER BY p.tenant_id,p.product_id`

const fillItemImagesSQL = `UPDATE catalog_items i SET
    content=i.content || g.value,
    version=i.version+1,
    index_revision=i.index_revision+1,
    index_pending=true,
    updated_at=now()
FROM jsonb_each($1::jsonb) g WHERE i.id=g.key::bigint AND ` + missingItemGallery

// ItemImages дополняет запись из сохранённой магазинной проекции.
type ItemImages struct{ pool *pgxpool.Pool }

// NewItemImages использует пул штатной команды заполнения.
func NewItemImages(pool *pgxpool.Pool) *ItemImages { return &ItemImages{pool: pool} }

// ImageSources возвращает только снимки создателей и последний просмотренный ключ страницы.
func (s *ItemImages) ImageSources(
	ctx context.Context, after ids.OfferID, limit int,
) ([]ports.ItemImageSource, ids.OfferID, error) {
	rows, err := s.pool.Query(ctx, itemImageSourcesSQL, after.Tenant, after.Product, limit)
	if err != nil {
		return nil, after, err
	}
	defer rows.Close()

	var sources []ports.ItemImageSource
	var next ids.OfferID
	for rows.Next() {
		var id *int64
		var image *string
		var assets []string
		if err := rows.Scan(&next.Tenant, &next.Product, &id, &image, &assets); err != nil {
			return nil, after, err
		}
		if id != nil {
			source := ports.ItemImageSource{ItemID: *id, Assets: assets}
			if image != nil {
				source.Image = *image
			}
			sources = append(sources, source)
		}
	}
	return sources, next, rows.Err()
}

// FillImages проверяет пустую или устаревшую галерею под блокировкой строки и ставит новую ревизию в очередь поиска.
func (s *ItemImages) FillImages(ctx context.Context, galleries map[int64]catalog.ItemGallery) (int64, error) {
	data, err := json.Marshal(galleries)
	if err != nil {
		return 0, err
	}
	tag, err := s.pool.Exec(ctx, fillItemImagesSQL, data)
	return tag.RowsAffected(), err
}
