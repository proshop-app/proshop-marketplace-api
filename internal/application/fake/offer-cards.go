package fake

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// GetMany читает выбранные карточки из одного поколения.
func (x *Index) GetMany(ctx context.Context, offerIDs []ids.OfferID) ([]ports.OfferDocument, error) {
	if x.BeforeGetMany != nil {
		if err := x.BeforeGetMany(ctx, offerIDs); err != nil {
			return nil, err
		}
	}

	offers := make([]ports.OfferDocument, 0, len(offerIDs))
	catalog.Read(&x.Generations, func(documents map[string]ports.OfferDocument) {
		for _, id := range offerIDs {
			offer, found := findDocument(documents, id.String())
			if found && offer.Visible {
				offers = append(offers, offer)
			}
		}
	})
	return offers, nil
}
