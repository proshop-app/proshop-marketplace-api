package catalog

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// BackfillItemImagePage возвращает курсор только после успешной фиксации пачки.
func BackfillItemImagePage(
	ctx context.Context, store ports.ItemImageStore, storage catalog.ImageStorageOrigin, after ids.OfferID, limit int,
) (ids.OfferID, int64, error) {
	sources, next, err := store.ImageSources(ctx, after, limit)
	if err != nil {
		return after, 0, err
	}
	galleries := make(map[int64]catalog.ItemGallery, len(sources))
	for _, source := range sources {
		if gallery := storage.Gallery(source.Image, source.Assets); len(gallery.Images) > 0 {
			galleries[source.ItemID] = gallery
		}
	}
	if len(galleries) == 0 {
		return next, 0, nil
	}
	count, err := store.FillImages(ctx, galleries)
	if err != nil {
		return after, 0, err
	}
	return next, count, nil
}
