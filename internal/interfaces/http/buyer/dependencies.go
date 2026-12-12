// Package buyer обслуживает HTTP-вход и возможности покупателя.
package buyer

import (
	"context"

	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	catalogview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/view"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	pricemoney "github.com/proshop-app/proshop-marketplace/pkg/money"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Auth           authScenarios
	TrustedProxies int
	Features       serviceScenarios
	Presentation   catalogview.OfferPresentation
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	auth           authScenarios
	trustedProxies int
	service        serviceScenarios
	presentation   catalogview.OfferPresentation
}

type authScenarios interface {
	Authenticate(context.Context, string) (buyer.Session, error)
	Bootstrap(ctx context.Context, token string, key string) (appbuyer.IssuedSession, error)
	CheckLogin(ctx context.Context, challengeID ids.UUID) (appbuyer.CheckResult, error)
	Logout(ctx context.Context, key string) error
	Refresh(ctx context.Context, key string) (appbuyer.IssuedSession, error)
	RefreshByProvider(ctx context.Context, providerRef string) error
	StartLogin(ctx context.Context, rawPhone string, ip string) (appbuyer.ChallengeView, error)
}

type serviceScenarios interface {
	DeleteSaved(ctx context.Context, id ids.UUID, kind ports.SavedKind, offer string) error
	Favorites(ctx context.Context, id ids.UUID, limit int, offset int) ([]appbuyer.SavedView, int, error)
	PatchProfile(ctx context.Context, id ids.UUID, patch appbuyer.ProfilePatch) (appbuyer.ProfileView, error)
	Profile(ctx context.Context, id ids.UUID) (appbuyer.ProfileView, error)
	PutSaved(ctx context.Context, id ids.UUID, kind ports.SavedKind, offer ids.OfferID, target *pricemoney.Money) error
	Region(ctx context.Context, id ids.UUID, ip string) (appbuyer.RegionView, error)
	Saved(ctx context.Context, id ids.UUID) ([]appbuyer.SavedView, error)
	Subscribe(ctx context.Context, id ids.UUID, tenant ids.TenantID, enabled ports.SubscriptionState) error
	Subscriptions(ctx context.Context, id ids.UUID) ([]ports.ShopCard, error)
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		auth:           deps.Auth,
		trustedProxies: deps.TrustedProxies,
		service:        deps.Features,
		presentation:   deps.Presentation,
	}
}
