package catalogitem

import (
	"context"
	"slices"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/variantref"
)

// ContentSource читает доступные для копирования фотографии.
type ContentSource interface {
	CopyableImages(context.Context, int64) ([]string, error)
}

// ContentCopy проверяет запрос импорта галереи перед записью в магазине.
type ContentCopy struct {
	variants VariantContentSource
	refs     variantref.Codec
	source   ContentSource
}

// NewContentCopy подключает проверяемый источник.
func NewContentCopy(source ContentSource) *ContentCopy {
	return &ContentCopy{source: source}
}

// AllowsImages проверяет актуальное разрешение на каждую фотографию из запроса.
func (c *ContentCopy) AllowsImages(ctx context.Context, itemID string, images []string) (bool, error) {
	id, err := taxonomy.ParseItemID(itemID)
	if err != nil || len(images) == 0 {
		return false, catalog.ErrItemInvalid
	}
	for _, image := range images {
		if !catalog.ValidItemImage(image) {
			return false, catalog.ErrItemInvalid
		}
	}

	allowed, err := c.source.CopyableImages(ctx, id)
	if err != nil {
		return false, err
	}
	for _, image := range images {
		if !slices.Contains(allowed, image) {
			return false, nil
		}
	}
	return true, nil
}
