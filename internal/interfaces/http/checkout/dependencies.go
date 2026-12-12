// Package checkout обслуживает HTTP-оформление, отмену и оплату покупок.
package checkout

import (
	"context"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Scenarios checkoutScenarios
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	checkouts checkoutScenarios
}

type checkoutScenarios interface {
	CancelPaidOrderView(
		ctx context.Context,
		buyerID ids.UUID,
		id ids.UUID,
		tenant ids.TenantID,
	) (appcheckout.ViewResult, error)
	CancelView(ctx context.Context, buyerID ids.UUID, id ids.UUID) (appcheckout.ViewResult, error)
	ConfirmView(ctx context.Context, buyerID ids.UUID, id ids.UUID) (appcheckout.ViewResult, error)
	CreateOrdersView(
		ctx context.Context,
		buyerID ids.UUID,
		id ids.UUID,
		contact checkout.Contact,
	) (appcheckout.ViewResult, error)
	CreateView(ctx context.Context, buyerID ids.UUID, rawKey string) (appcheckout.ViewResult, error)
	FinishPayment(context.Context, ids.UUID, ids.UUID, bool) (string, appcheckout.ViewResult, error)
	Get(context.Context, ids.UUID, ids.UUID) (checkout.State, error)
	GetView(ctx context.Context, buyerID ids.UUID, id ids.UUID) (appcheckout.ViewResult, error)
	PaymentReturnURL(ids.UUID) string
	PaymentView(context.Context, ids.UUID, ids.UUID) (appcheckout.PaymentView, error)
	QuoteView(
		ctx context.Context,
		buyerID ids.UUID,
		id ids.UUID,
		carrier delivery.Carrier,
		pointCode string,
		city string,
	) (appcheckout.ViewResult, error)
	RemoveGroupView(
		ctx context.Context,
		buyerID ids.UUID,
		id ids.UUID,
		tenant ids.TenantID,
	) (appcheckout.ViewResult, error)
	StartPayment(context.Context, ids.UUID, ids.UUID) (appcheckout.ViewResult, error)
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		checkouts: deps.Scenarios,
	}
}
