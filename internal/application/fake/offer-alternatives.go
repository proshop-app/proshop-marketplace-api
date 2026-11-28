package fake

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// AlternativeOffers подменяет отбор идентификаторов по модели в тестах приложения.
type AlternativeOffers func(context.Context, string, ids.TenantID) (ports.AlternativeSelection, error)

// SelectAlternatives передаёт отбор тестовому обработчику.
func (selectOffers AlternativeOffers) SelectAlternatives(
	ctx context.Context, modelKey string, exclude ids.TenantID,
) (ports.AlternativeSelection, error) {
	return selectOffers(ctx, modelKey, exclude)
}

// GetMany читает выбранные карточки из одного поколения.
func (x *Index) GetMany(ctx context.Context, offerIDs []ids.OfferID) ([]ports.OfferDocument, error) {
	if x.BeforeGetMany != nil {
		if err := x.BeforeGetMany(ctx, offerIDs); err != nil {
			return nil, err
		}
	}

	x.mu.Lock()
	defer x.mu.Unlock()

	offers := make([]ports.OfferDocument, 0, len(offerIDs))
	for _, id := range offerIDs {
		offer, found := x.getLocked(id.String())
		if found && offer.Visible {
			offers = append(offers, offer)
		}
	}
	return offers, nil
}
