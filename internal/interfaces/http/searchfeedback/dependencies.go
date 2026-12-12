// Package searchfeedback принимает HTTP-обратную связь о поиске.
package searchfeedback

import (
	"context"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/application/searchfeedback"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Feedback       feedbackScenarios
	Keys           keysScenarios
	Auth           searchfeedback.AccessBuyer
	TrustedProxies int
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	feedback       feedbackScenarios
	keys           keysScenarios
	auth           searchfeedback.AccessBuyer
	trustedProxies int
}

type feedbackScenarios interface {
	Submit(ctx context.Context, address string, event ports.SearchFeedback, buyerKey func() string) bool
}

type keysScenarios interface {
	FromAccess(ctx context.Context, auth searchfeedback.AccessBuyer, token string, budget time.Duration) string
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		feedback:       deps.Feedback,
		keys:           deps.Keys,
		auth:           deps.Auth,
		trustedProxies: deps.TrustedProxies,
	}
}
