// Package synonyms предоставляет HTTP-доступ к поисковым синонимам.
package synonyms

import (
	"context"

	appsynonyms "github.com/proshop-app/proshop-marketplace/internal/application/synonyms"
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
	Disable(ctx context.Context, id string, change appsynonyms.OperatorChange) (int64, error)
	List(ctx context.Context, after string, limit int) (appsynonyms.Page, error)
	ReplaceStopList(
		ctx context.Context,
		terms []string,
		change appsynonyms.OperatorChange,
	) (appsynonyms.StopList, error)
	Snapshot(ctx context.Context, known int64) (int64, []byte, error)
	StopList(ctx context.Context) (appsynonyms.StopList, error)
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		service: deps.Service,
	}
}
