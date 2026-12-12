// Package catalog предоставляет витрине HTTP-выдачу и карточки предложений.
package catalog

import (
	"context"
	"net/http"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Queries queriesScenarios
	Search  searchIdentity
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	queries queriesScenarios
	search  searchIdentity
}

type queriesScenarios interface {
	OfferAttributes(ports.OfferDocument) []appcatalog.OfferAttribute
	ItemSellers(ctx context.Context, query ports.ItemSellersQuery) (ports.ItemSellersPage, error)
	Offer(ctx context.Context, offerID ids.OfferID) (ports.OfferDocument, error)
	OfferByURL(ctx context.Context, slug string, url string) (ports.OfferDocument, error)
	Offers(ctx context.Context, offerIDs []ids.OfferID) ([]ports.OfferDocument, error)
	Recommend(ctx context.Context, request appcatalog.RecommendationRequest) (appcatalog.Recommendations, error)
	Reviews(ctx context.Context, id ids.OfferID, limit int, offset int) (ports.ReviewPage, error)
	Search(ctx context.Context, query ports.OfferQuery) (appcatalog.OfferList, error)
	Variants(ctx context.Context, tenantID string, groupID string) (*appcatalog.VariantBlock, error)
}

type searchIdentity interface {
	BuyerKey(*http.Request) string
	FeedbackEnabled() bool
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		queries: deps.Queries,
		search:  deps.Search,
	}
}
