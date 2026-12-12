// Package cart предоставляет HTTP-доступ к корзине покупателя.
package cart

import (
	"context"

	appcart "github.com/proshop-app/proshop-marketplace/internal/application/cart"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Scenarios cartScenarios
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	carts cartScenarios
}

type cartScenarios interface {
	NewAddKey(ids.UUID) string
	GetView(ctx context.Context, buyerID ids.UUID) (appcart.View, error)
	AddOnceView(
		ctx context.Context,
		buyerID ids.UUID,
		offerID ids.OfferID,
		quantity int,
		key string,
	) (appcart.View, error)
	SetQuantityView(ctx context.Context, buyerID ids.UUID, offerID ids.OfferID, quantity int) (appcart.View, error)
	RemoveView(ctx context.Context, buyerID ids.UUID, offerID ids.OfferID) (appcart.View, error)
	VerifyView(ctx context.Context, buyerID ids.UUID) (appcart.View, error)
	SetPromoView(ctx context.Context, buyerID ids.UUID, tenant ids.TenantID, code string) (appcart.View, error)
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		carts: deps.Scenarios,
	}
}
