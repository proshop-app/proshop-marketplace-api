// Package moderation обслуживает операторское API модерации.
package moderation

import (
	"context"

	appmoderation "github.com/proshop-app/proshop-marketplace/internal/application/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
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
	AddReason(ctx context.Context, reason moderation.ReasonCode) error
	Allow(ctx context.Context, cmd appmoderation.DecisionCommand) (moderation.CaseState, error)
	BulkAllow(ctx context.Context, cmd appmoderation.BulkCommand) (moderation.BulkResult, error)
	BulkCount(ctx context.Context, selector moderation.BulkSelector) (moderation.BulkCounts, error)
	CaseDetails(ctx context.Context, id ids.UUID) (appmoderation.CaseView, error)
	CreateStopPhrase(ctx context.Context, text string, actor moderation.Actor) (moderation.StopPhrase, error)
	GetOffer(ctx context.Context, offer ids.OfferID) (appmoderation.OfferView, error)
	ListCases(ctx context.Context, f moderation.Filter) (appmoderation.CasePage, error)
	ListReasons(ctx context.Context) ([]moderation.ReasonCode, error)
	ListStopPhrases(ctx context.Context) ([]moderation.StopPhrase, error)
	ListVerdicts(ctx context.Context, f moderation.Filter) (appmoderation.VerdictPage, error)
	OpenCase(ctx context.Context, offer ids.OfferID, note string, actor moderation.Actor) (moderation.CaseState, error)
	PutReason(ctx context.Context, reason moderation.ReasonCode) error
	Reject(ctx context.Context, cmd appmoderation.DecisionCommand) (moderation.CaseState, error)
	RemoveStopPhrase(ctx context.Context, text string) error
	Rules(ctx context.Context) (appmoderation.RulesView, error)
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		service: deps.Service,
	}
}
