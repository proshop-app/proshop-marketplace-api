package catalog

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// SellerCountView передаёт диагностику обогащения карточек продавцами.
type SellerCountView struct {
	Warning  error
	Canceled bool
}

// SearchView обогащает выдачу одним пакетным запросом счётчиков.
func (q *Queries) SearchView(
	ctx context.Context,
	query ports.OfferQuery,
	sellers ports.SellersCounts,
	buyerKey func() string,
) (OfferList, SellerCountView, error) {
	if query.Observe {
		query.BuyerKey = buyerKey()
	}
	result, err := q.Search(ctx, query)
	if err != nil {
		return OfferList{}, SellerCountView{}, err
	}
	return result, SellerCountsView(ctx, sellers, result.Items), nil
}

// OfferView дополняет карточку числом продавцов.
func (q *Queries) OfferView(
	ctx context.Context,
	id ids.OfferID,
	sellers ports.SellersCounts,
) (OfferCard, SellerCountView, error) {
	item, err := q.Offer(ctx, id)
	if err != nil {
		return OfferCard{}, SellerCountView{}, err
	}
	cards := []OfferCard{item}
	diagnostics := SellerCountsView(ctx, sellers, cards)
	return cards[0], diagnostics, nil
}

// OffersView дополняет карточки по списку идентификаторов одним запросом счётчиков.
func (q *Queries) OffersView(
	ctx context.Context,
	ids []ids.OfferID,
	sellers ports.SellersCounts,
) ([]OfferCard, SellerCountView, error) {
	cards, err := q.Offers(ctx, ids)
	if err != nil {
		return nil, SellerCountView{}, err
	}
	return cards, SellerCountsView(ctx, sellers, cards), nil
}

// RecommendView дополняет рекомендации одним запросом счётчиков.
func (q *Queries) RecommendView(
	ctx context.Context,
	request RecommendationRequest,
	sellers ports.SellersCounts,
) (Recommendations, SellerCountView, error) {
	result, err := q.Recommend(ctx, request)
	if err != nil {
		return Recommendations{}, SellerCountView{}, err
	}
	return result, SellerCountsView(ctx, sellers, result.Items), nil
}

// SellerCountsView различает отмену запроса и сбой подсчёта продавцов.
func SellerCountsView(ctx context.Context, sellers ports.SellersCounts, cards []OfferCard) SellerCountView {
	err := PopulateSellers(ctx, sellers, cards)
	if ctx.Err() != nil {
		return SellerCountView{Canceled: true}
	}
	return SellerCountView{Warning: err}
}
