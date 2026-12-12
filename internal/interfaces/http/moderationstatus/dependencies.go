// Package moderationstatus предоставляет магазинам HTTP-статусы модерации предложений.
package moderationstatus

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/moderationstatus"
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
	Get(ctx context.Context, tenant ids.TenantID, products []ids.ProductID) (moderationstatus.Snapshot, error)
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		service: deps.Service,
	}
}
