// Package returns обслуживает HTTP-заявки на возврат, вложения и споры.
package returns

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	appreturns "github.com/proshop-app/proshop-marketplace/internal/application/returns"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Service serviceScenarios
	Access  accessScenarios
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	service serviceScenarios
	access  accessScenarios
}

type serviceScenarios interface {
	AdmitReadOptions(context.Context, string) error
	BuyerPhotos(
		ctx context.Context,
		buyer ids.UUID,
		purchase ids.UUID,
		tenant ids.TenantID,
		id ids.UUID,
	) ([]ports.ReturnPhotoLink, error)
	Carriers(ctx context.Context, buyer ids.UUID, purchase ids.UUID, tenant ids.TenantID) ([]delivery.Carrier, error)
	Dispute(ctx context.Context, tenant ids.TenantID, id ids.UUID, operator string) (returns.Card, error)
	Disputes(ctx context.Context, after string, size string) (returns.Page, error)
	Get(
		ctx context.Context,
		buyer ids.UUID,
		purchase ids.UUID,
		tenant ids.TenantID,
		id ids.UUID,
	) (returns.Record, error)
	List(ctx context.Context, buyer ids.UUID, purchase ids.UUID, after string, size string) (returns.Page, error)
	Photos(ctx context.Context, tenant ids.TenantID, id ids.UUID, operator string) ([]ports.ReturnPhotoLink, error)
	PickupPoints(
		ctx context.Context,
		buyer ids.UUID,
		purchase ids.UUID,
		tenant ids.TenantID,
		input appreturns.PickupInput,
	) (ports.ReturnPickupPage, error)
	Resolve(ctx context.Context, tenant ids.TenantID, id ids.UUID, decision ports.ResolveReturn) (returns.Card, error)
	Submit(
		ctx context.Context,
		buyer ids.UUID,
		purchase ids.UUID,
		key ids.UUID,
		input appreturns.Submission,
	) ([]appreturns.GroupResult, error)
	Upload(
		ctx context.Context,
		buyer ids.UUID,
		purchase ids.UUID,
		key ids.UUID,
		tenant ids.TenantID,
		file ports.ReturnUpload,
	) (ports.ReturnPhoto, error)
}

type accessScenarios interface {
	BuyerIDFromAccess(context.Context, string) (ids.UUID, error)
	BuyerIDFromAccessAfter(context.Context, string, func(context.Context, string) error) (ids.UUID, error)
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		service: deps.Service,
		access:  deps.Access,
	}
}
