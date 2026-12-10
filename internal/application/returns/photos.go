package returns

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Upload проверяет покупку и направляет поток фото её магазину.
func (s *Service) Upload(
	ctx context.Context, buyer, purchase, key ids.UUID, tenant ids.TenantID, file ports.ReturnUpload,
) (ports.ReturnPhoto, error) {
	if err := validateUpload(file); err != nil {
		return ports.ReturnPhoto{}, err
	}
	if err := s.allowAction(ctx, buyer); err != nil {
		return ports.ReturnPhoto{}, err
	}
	address, err := s.uploadAddress(ctx, buyer, purchase, key, tenant)
	if err != nil {
		return ports.ReturnPhoto{}, err
	}
	photo, err := s.shops.UploadReturnPhoto(ctx, address, buyer, file)
	return photo, shopError(ctx, address, err)
}

func (s *Service) uploadAddress(
	ctx context.Context, buyer, purchase, key ids.UUID, tenant ids.TenantID,
) (returns.Address, error) {
	group, err := s.reader.BuyerGroup(ctx, buyer, purchase, tenant)
	if err != nil {
		return returns.Address{}, err
	}
	return returnAddress(purchase, key, group), nil
}

func validateUpload(file ports.ReturnUpload) error {
	if file.Size > returns.MaxPhotoBytes {
		return returns.ErrPhotoSize
	}
	if file.Size < returns.MinPhotoBytes || file.Body == nil {
		return returns.ErrPhoto
	}
	switch file.ContentType {
	case "image/jpeg", "image/png", "image/webp":
		return nil
	}
	return returns.ErrPhoto
}
