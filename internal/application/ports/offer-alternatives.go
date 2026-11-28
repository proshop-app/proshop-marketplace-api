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
	IDs       []ids.OfferID
	Total     int
	Truncated bool
}

// AlternativeOffers выбирает видимые предложения той же модели у других магазинов.
type AlternativeOffers interface {
	SelectAlternatives(ctx context.Context, modelKey string, exclude ids.TenantID) (AlternativeSelection, error)
}

// OfferCards читает исходную карточку и выбранные предложения одним пакетом.
type OfferCards interface {
	OfferReader
	GetMany(ctx context.Context, offers []ids.OfferID) ([]OfferDocument, error)
}
