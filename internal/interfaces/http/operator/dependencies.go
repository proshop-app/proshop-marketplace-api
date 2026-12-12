// Package operator обслуживает HTTP-вход оператора, ленту обновлений и очередь событий.
package operator

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/messaging"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/operator"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Auth           authScenarios
	Updates        updatesScenarios
	Events         eventsScenarios
	Origin         string
	TrustedProxies int
	Token          string
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	auth           authScenarios
	updates        updatesScenarios
	events         eventsScenarios
	origin         string
	trustedProxies int
	token          string
}

type authScenarios interface {
	Current(ctx context.Context, token string) (operator.Principal, error)
	Login(
		ctx context.Context,
		email string,
		password string,
		ip string,
		previous string,
	) (operator.Principal, ports.IdentityAccess, error)
	Logout(ctx context.Context, key string) error
	Profile(ctx context.Context, token string, key string) (operator.Principal, ports.IdentityAccess, error)
	Refresh(ctx context.Context, key string) (operator.Principal, ports.IdentityAccess, error)
	RequireLive(ctx context.Context, key string) error
}

type updatesScenarios interface {
	Arrivals(ctx context.Context, section ports.OperatorList, after int64, through int64) (int64, error)
	Snapshot(ctx context.Context) (ports.OperatorUpdates, error)
}

type eventsScenarios interface {
	DecideWithKey(
		ctx context.Context,
		actor operator.Principal,
		id int64,
		expectedVersion int64,
		retry bool,
		note string,
		key string,
	) (ports.ParkedEvent, error)
	List(ctx context.Context, actor operator.Principal, f ports.EventFilter) (messaging.EventPage, error)
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		auth:           deps.Auth,
		updates:        deps.Updates,
		events:         deps.Events,
		origin:         deps.Origin,
		trustedProxies: deps.TrustedProxies,
		token:          deps.Token,
	}
}
