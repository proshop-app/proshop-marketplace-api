// Package promotion обслуживает HTTP-кампании, рекламные места и события продвижения.
package promotion

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	apppromotion "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	catalogview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/view"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	pricemoney "github.com/proshop-app/proshop-marketplace/pkg/money"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Service        serviceScenarios
	Stores         storeScenarios
	Banners        bannerScenarios
	TrustedProxies int
	Presentation   catalogview.OfferPresentation
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	service        serviceScenarios
	stores         storeScenarios
	banners        bannerScenarios
	trustedProxies int
	presentation   catalogview.OfferPresentation
}

type storeScenarios interface {
	Sponsored(ctx context.Context) ([]apppromotion.SponsoredStore, error)
}

type bannerScenarios interface {
	Sponsored(ctx context.Context, category string) ([]apppromotion.SponsoredBanner, error)
	ShopCategories(ctx context.Context, tenant ids.TenantID) ([]ports.StoreCategory, error)
}

type serviceScenarios interface {
	Availability(
		ctx context.Context,
		code string,
		position int,
		from string,
		weeks int,
		category string,
	) (apppromotion.Availability, error)
	Calendar(ctx context.Context, code string, from string, to string, category string) (apppromotion.Calendar, error)
	ConfigurePlacement(
		ctx context.Context,
		code string,
		limit int,
		price pricemoney.Money,
		prices map[int]pricemoney.Money,
		active bool,
		expectedVersion int64,
	) (promotion.PlacementState, error)
	CreateCampaign(
		ctx context.Context,
		access apppromotion.Access,
		input apppromotion.CampaignInput,
	) (apppromotion.Campaign, error)
	Decide(
		ctx context.Context,
		access apppromotion.Access,
		id ids.UUID,
		command apppromotion.Command,
	) (apppromotion.Campaign, error)
	Decisions(ctx context.Context, access apppromotion.Access, id ids.UUID) ([]promotion.Decision, error)
	Delete(ctx context.Context, access apppromotion.Access, id ids.UUID) error
	EditCampaign(
		ctx context.Context,
		access apppromotion.Access,
		id ids.UUID,
		expectedVersion int64,
		changes apppromotion.CampaignChanges,
	) (apppromotion.Campaign, error)
	Get(ctx context.Context, access apppromotion.Access, id ids.UUID) (apppromotion.Campaign, error)
	ListCampaigns(
		ctx context.Context,
		access apppromotion.Access,
		filter promotion.Filter,
	) (apppromotion.Page, int, error)
	Overview(ctx context.Context, from string, to string) (apppromotion.Overview, error)
	PlacementViews(ctx context.Context, tenant bool) (apppromotion.PlacementListView, error)
	RecordEvents(ctx context.Context, address string, events []promotion.Beacon) error
	Sponsored(ctx context.Context, query ports.OfferQuery) ([]apppromotion.Sponsored, error)
	Stats(
		ctx context.Context,
		access apppromotion.Access,
		id ids.UUID,
		from string,
		to string,
	) ([]promotion.Counter, error)
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		service:        deps.Service,
		stores:         deps.Stores,
		banners:        deps.Banners,
		trustedProxies: deps.TrustedProxies,
		presentation:   deps.Presentation,
	}
}
