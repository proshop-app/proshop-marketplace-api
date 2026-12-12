// Package participant обслуживает публичное и служебное API магазинов.
package participant

import (
	"context"

	appparticipant "github.com/proshop-app/proshop-marketplace/internal/application/participant"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Service       serviceScenarios
	BuyerFeatures appparticipant.ShopSubscribers
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	service       serviceScenarios
	buyerFeatures appparticipant.ShopSubscribers
}

type serviceScenarios interface {
	ApplyDecision(
		ctx context.Context,
		id ids.TenantID,
		action appparticipant.OperatorAction,
		trust string,
		decision participant.Decision,
	) (appparticipant.View, error)
	Create(ctx context.Context, cmd appparticipant.CreateCommand) (appparticipant.View, error)
	Get(ctx context.Context, tenantID ids.TenantID) (appparticipant.View, error)
	List(ctx context.Context, page participant.Page) (appparticipant.List, error)
	ListDecisions(ctx context.Context, tenant ids.TenantID, page participant.Page) (appparticipant.DecisionPage, error)
	ModerateCard(
		ctx context.Context,
		tenant ids.TenantID,
		key string,
		hide bool,
		decision participant.Decision,
	) (appparticipant.View, error)
	ParticipationView(ctx context.Context, id ids.TenantID, submit bool) (appparticipant.View, error)
	Return(ctx context.Context, tenant ids.TenantID, decision participant.Decision) (appparticipant.View, error)
	SetDelivery(
		ctx context.Context,
		tenantID ids.TenantID,
		settings participant.DeliverySettings,
		version int64,
	) (appparticipant.View, error)
	ShopDirectory(ctx context.Context, previous int64) (ports.ShopDirectory, error)
	ShopView(
		ctx context.Context,
		slug string,
		buyerID ids.UUID,
		subscriptions appparticipant.ShopSubscribers,
	) (appparticipant.ShopView, error)
	Shops(ctx context.Context, category string, limit int, offset int) (ports.ShopPage, error)
	StorePageSummary(ctx context.Context, tenant ids.TenantID) (ports.StoreSummary, error)
	SyncSettings(ctx context.Context, tenant ids.TenantID) error
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		service:       deps.Service,
		buyerFeatures: deps.BuyerFeatures,
	}
}
