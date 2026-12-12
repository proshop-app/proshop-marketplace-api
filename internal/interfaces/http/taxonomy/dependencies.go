// Package taxonomy обслуживает HTTP-версии таксономии, категории и словари.
package taxonomy

import (
	"context"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	apptaxonomy "github.com/proshop-app/proshop-marketplace/internal/application/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Service serviceScenarios
	Catalog catalogScenarios
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	service serviceScenarios
	catalog catalogScenarios
	sources dictionarySourcesCache
}

type serviceScenarios interface {
	Current(ctx context.Context) (taxonomy.Definition, error)
	DeleteDictionaryBinding(ctx context.Context, categoryID string, attributeCode string, expected int64) (int64, error)
	LoadPartWithOptions(
		ctx context.Context,
		part string,
		input taxonomy.Definition,
		expected int64,
		options apptaxonomy.LoadOptions,
	) (int64, error)
	PutDictionaryBinding(ctx context.Context, binding taxonomy.DictionaryBinding, expected int64) (int64, error)
	RevalidationFailures(ctx context.Context, after ports.OfferKey, limit int) ([]ports.RevalidationFailure, error)
}

type catalogScenarios interface {
	Publication(ctx context.Context, id ids.OfferID) (appcatalog.PublicationView, error)
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		service: deps.Service,
		catalog: deps.Catalog,
	}
}
