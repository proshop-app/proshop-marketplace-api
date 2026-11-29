package searchapi

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type offerCardsQuery struct {
	Offers []offerIdentity `json:"offers"`
}

type offerCardsResponse struct {
	Items []offerDocument `json:"items"`
}

// GetMany читает полные видимые карточки по списку SKU одним запросом к поиску.
func (x *Index) GetMany(ctx context.Context, offerIDs []ids.OfferID) ([]ports.OfferDocument, error) {
	if len(offerIDs) == 0 {
		return nil, nil
	}
	if len(offerIDs) > ports.MaxAlternativeShops*ports.MaxOffersPerAlternativeShop {
		return nil, ErrInvalid.WithMessage("слишком много предложений в пакете")
	}
	request := offerCardsQuery{Offers: make([]offerIdentity, 0, len(offerIDs))}
	pending := make(map[ids.OfferID]bool, len(offerIDs))
	for _, id := range offerIDs {
		request.Offers = append(request.Offers, offerIdentity{
			TenantID:  string(id.Tenant),
			ProductID: string(id.Product),
		})
		pending[id] = true
	}

	var response offerCardsResponse
	if _, err := x.read(ctx, "/offer-cards", request, &response); err != nil {
		return nil, err
	}
	if response.Items == nil {
		return nil, ErrUnavailable.WithMessage("поиск не вернул пакет предложений")
	}
	cards := make([]ports.OfferDocument, 0, len(response.Items))
	for _, item := range response.Items {
		id := ids.OfferID{Tenant: ids.TenantID(item.TenantID), Product: ids.ProductID(item.ProductID)}
		if !pending[id] || !item.Visible {
			return nil, ErrUnavailable.WithMessage("поиск вернул неожиданное предложение")
		}
		delete(pending, id)
		doc, err := fromDocument(item)
		if err != nil {
			return nil, err
		}
		cards = append(cards, doc)
	}
	return cards, nil
}
