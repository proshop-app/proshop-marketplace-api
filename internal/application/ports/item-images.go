package ports

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// ItemImageSource содержит фотографии создателя для пустой записи площадки.
type ItemImageSource struct {
	ItemID int64
	Image  string
	Assets []string
}

// ItemImageStore читает страницу по ключу предложения и дополняет пустые галереи одной записью пачки.
type ItemImageStore interface {
	ImageSources(context.Context, ids.OfferID, int) ([]ItemImageSource, ids.OfferID, error)
	FillImages(context.Context, map[int64]catalog.ItemGallery) (int64, error)
}
