package ports

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	// MaxAlternativeShops — предел магазинов в ответе о других продавцах.
	MaxAlternativeShops = 20
	// MaxOffersPerAlternativeShop — предел вариантов на магазин.
	MaxOffersPerAlternativeShop = 50
)

// AlternativeSelection содержит идентификаторы видимых вариантов и число магазинов до ограничения.
type AlternativeSelection struct {
	Offers    []OfferDocument
	Total     int
	Truncated bool
}

// AlternativeOffers выбирает видимые предложения того же товара у других магазинов.
type AlternativeOffers interface {
	SelectAlternatives(ctx context.Context, id ids.OfferID) (AlternativeSelection, error)
}
