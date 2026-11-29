package catalog

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

var errOffersUnavailable = errs.New(errs.Unavailable, "catalog.offers_unavailable", "предложения недоступны")

// Offers возвращает доступные карточки в порядке входа, без загрузки вариантов.
func (q *Queries) Offers(ctx context.Context, offerIDs []ids.OfferID) ([]OfferCard, error) {
	docs, err := q.index.GetMany(ctx, offerIDs)
	if err != nil {
		return nil, errOffersUnavailable.Wrap(err)
	}
	byID := make(map[string]OfferCard, len(docs))
	for _, doc := range docs {
		if doc.Visible {
			byID[doc.ID] = OfferCard{Offer: doc}
		}
	}
	cards := make([]OfferCard, 0, len(docs))
	for _, id := range offerIDs {
		if card, ok := byID[id.String()]; ok {
			cards = append(cards, card)
		}
	}
	return cards, nil
}
