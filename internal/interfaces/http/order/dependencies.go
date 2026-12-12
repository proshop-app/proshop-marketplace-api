// Package order предоставляет покупателям и операторам HTTP-списки покупок.
package order

import (
	"context"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Scenarios checkoutsScenarios
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	checkouts checkoutsScenarios
}

type checkoutsScenarios interface {
	OperatorViews(
		ctx context.Context,
		after checkout.ListCursor,
		stuck bool,
		encode appcheckout.Encoder,
	) (appcheckout.OrderListView, error)
	PickupHistory(context.Context, ids.UUID) ([]checkout.Selection, error)
	PurchaseViews(
		ctx context.Context,
		buyerID ids.UUID,
		after ids.UUID,
		encode appcheckout.Encoder,
	) (appcheckout.OrderListView, error)
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		checkouts: deps.Scenarios,
	}
}
