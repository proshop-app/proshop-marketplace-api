// Package catalogitem обслуживает операторское API товарных карточек и проверку изображений.
package catalogitem

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Operator    operatorScenarios
	ContentCopy contentCopyScenarios
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	operator    operatorScenarios
	contentCopy contentCopyScenarios
}

type operatorScenarios interface {
	Conflicts(context.Context, catalogitem.Page) ([]catalog.ItemConflict, error)
	Detach(ctx context.Context, id int64, key ids.OfferID, version int64, actor string) error
	Edit(ctx context.Context, id int64, version int64, patch catalogitem.Edit, actor string) (catalog.ItemRecord, error)
	Item(context.Context, int64) (catalog.ItemRecord, error)
	Items(context.Context, catalogitem.Page) ([]catalog.ItemRecord, error)
	Merge(
		ctx context.Context,
		id int64,
		version int64,
		target int64,
		targetVersion int64,
		actor string,
	) (catalog.ItemRecord, error)
	Offers(context.Context, int64, catalogitem.Page) ([]catalog.LinkedOffer, error)
	Resolve(ctx context.Context, id int64, version int64, target *int64, actor string) (catalog.ItemConflict, error)
}

type contentCopyScenarios interface {
	AllowsImages(context.Context, string, []string) (bool, error)
	AllowsVariants(
		context.Context,
		string,
		string,
		[]catalogitem.VariantCopyRequest,
	) (catalogitem.VariantCopyResult, error)
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		operator:    deps.Operator,
		contentCopy: deps.ContentCopy,
	}
}
