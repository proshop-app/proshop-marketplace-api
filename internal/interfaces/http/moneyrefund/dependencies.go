// Package moneyrefund обслуживает операторское API денежных возвратов.
package moneyrefund

import (
	"context"

	appmoneyrefund "github.com/proshop-app/proshop-marketplace/internal/application/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Service serviceScenarios
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	service serviceScenarios
}

type serviceScenarios interface {
	Detail(ctx context.Context, id ids.UUID, before string, rawLimit string) (appmoneyrefund.OperatorDetail, error)
	List(ctx context.Context, state string, tenant string, after string, limit string) (appmoneyrefund.Page, error)
	Retry(ctx context.Context, command ports.RefundCommand) (ports.RefundCommand, error)
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		service: deps.Service,
	}
}
