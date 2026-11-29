package catalog

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/offerview"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/regions"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

const (
	// RecommendationContextHome выбирает рекомендации для главной страницы.
	RecommendationContextHome = "home"
	// RecommendationContextOffer выбирает похожие предложения для карточки.
	RecommendationContextOffer = "offer"

	// MaxViewedOffers ограничивает число переданных просмотров до удаления повторов.
	MaxViewedOffers = 20

	recommendationCacheCapacity = 512
	recommendationCacheTTL      = time.Minute
	recommendationLoadTimeout   = 5 * time.Second
)

// RecommendationRequest — контекст рекомендации и регион доставки.
type RecommendationRequest struct {
	Context string
	Viewed  []ids.OfferID
	OfferID ids.OfferID
	BuyerID ids.UUID
	Region  string
	Limit   int
}

// Recommendations — карточки с объяснением правила отбора.
type Recommendations struct {
	Items  []OfferCard
	Reason string
}

type recommendationCacheEntry struct {
	states  []ports.OfferState
	expires time.Time
}

type recommendationLoad struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	states  []ports.OfferState
	err     error
}

// Reviews не раскрывает отзывы скрытого предложения.
func (q *Queries) Reviews(ctx context.Context, id ids.OfferID, limit, offset int) (ports.ReviewPage, error) {
	query, err := normalize(ports.OfferQuery{Limit: limit, Offset: offset})
	if err != nil {
		return ports.ReviewPage{}, err
	}
	doc, found, err := q.index.Get(ctx, id.String())
	if err != nil {
		return ports.ReviewPage{}, err
	}
	if !found || !doc.Visible {
		return ports.ReviewPage{}, catalog.ErrOfferNotFound
	}
	return q.platform.ProductReviews(ctx, id.Tenant, id.Product, query.Limit, query.Offset)
}

// Recommend читает кандидатов пачкой; пустой персональный отбор заменяет популярным.
func (q *Queries) Recommend(ctx context.Context, request RecommendationRequest) (Recommendations, error) {
	result := Recommendations{Items: []OfferCard{}, Reason: "popular"}
	if request.Context != RecommendationContextHome && request.Context != RecommendationContextOffer ||
		(request.Region != "" && !regions.ValidRU(request.Region)) {
		return result, ErrInvalidQuery.WithMessage("неизвестный контекст или регион")
	}
	viewed, err := normalizeViewed(request.Viewed)
	if err != nil {
		return result, err
	}
	request.Viewed = viewed
	query, err := normalize(ports.OfferQuery{Limit: request.Limit})
	if err != nil {
		return result, err
	}
	filter := ports.RecommendationFilter{
		Limit:  query.Limit,
		Region: request.Region,
	}
	if request.Context == RecommendationContextOffer {
		var state ports.OfferState
		err = q.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
			var readErr error
			state, readErr = tx.Offers().Offer(ctx, request.OfferID.Tenant, request.OfferID.Product)
			return readErr
		})
		if err != nil {
			return result, err
		}
		doc, ok := offerview.Document(state)
		if !ok || !doc.Visible {
			return result, catalog.ErrOfferNotFound
		}
		low, high := recommendationPriceBounds(doc.Price)
		filter.PriceMin, filter.PriceMax = &low, &high
		filter.Categories = []string{doc.CategoryID}
		filter.Excluded = []ids.OfferID{request.OfferID}
		filter.OtherTenant = request.OfferID.Tenant
		result.Reason = "similar"
	} else {
		if err := q.homeInterests(ctx, request, &filter); err != nil {
			return result, err
		}
		if len(filter.Categories) > 0 {
			result.Reason = "personal"
		}
	}
	states, err := q.recommendCandidates(ctx, request, filter)
	if err != nil {
		return result, err
	}
	appendRecommendations(&result, states, filter.OtherTenant)
	if result.Reason == "personal" && len(result.Items) == 0 {
		filter.Categories = nil
		result.Reason = "popular"
		states, err = q.recommendations.Recommend(ctx, filter)
		if err != nil {
			return result, err
		}
		appendRecommendations(&result, states, "")
	}
	return result, q.fillRecommendationCounts(ctx, result.Items)
}

func appendRecommendations(
	result *Recommendations,
	states []ports.OfferState,
	otherTenant ids.TenantID,
) {
	for _, state := range states {
		doc, ok := offerview.Document(state)
		if !ok || !doc.Visible {
			continue
		}
		result.Items = append(result.Items, OfferCard{Offer: doc})
	}
	if otherTenant != "" {
		sort.SliceStable(result.Items, func(i, j int) bool {
			return result.Items[i].Offer.TenantID != string(otherTenant) &&
				result.Items[j].Offer.TenantID == string(otherTenant)
		})
	}
}

// recommendCandidates разделяет общий отбор; домашние интересы покупателей не кэшируются.
func (q *Queries) recommendCandidates(
	ctx context.Context,
	request RecommendationRequest,
	filter ports.RecommendationFilter,
) ([]ports.OfferState, error) {
	if request.Context == RecommendationContextHome && request.BuyerID != "" {
		return q.recommendations.Recommend(ctx, filter)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(filter)
	if err != nil {
		return nil, err
	}
	key := request.Context + ":" + string(raw)
	q.recommendationMu.Lock()
	entry, found := q.recommendationCache[key]
	if found && q.clock.Now().Before(entry.expires) {
		q.recommendationMu.Unlock()
		return entry.states, nil
	}
	pending := q.recommendationLoads[key]
	if pending == nil {
		// Общий SQL слушает срок загрузки и отмену последнего ожидающего клиента.
		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recommendationLoadTimeout)
		pending = &recommendationLoad{done: make(chan struct{}), cancel: cancel}
		if q.recommendationLoads == nil {
			q.recommendationLoads = make(map[string]*recommendationLoad)
		}
		q.recommendationLoads[key] = pending
		safego.Run(
			"catalog.recommendations",
			func() error {
				var err error
				pending.states, err = q.recommendations.Recommend(loadCtx, filter)
				return err
			},
			func(err error) {
				q.finishRecommendations(loadCtx, key, pending, err)
			},
		)
	}
	pending.waiters++
	q.recommendationMu.Unlock()
	defer func() {
		q.recommendationMu.Lock()
		defer q.recommendationMu.Unlock()
		pending.waiters--
		if pending.waiters == 0 {
			pending.cancel()
			if q.recommendationLoads[key] == pending {
				delete(q.recommendationLoads, key)
			}
		}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-pending.done:
		return pending.states, pending.err
	}
}

// finishRecommendations закрывает общую загрузку при любом итоге, в том числе при
// панике отбора: ожидающие получают ошибку сразу, а не по сроку своего запроса.
func (q *Queries) finishRecommendations(
	ctx context.Context,
	key string,
	pending *recommendationLoad,
	err error,
) {
	defer pending.cancel()
	pending.err = err
	if pending.err == nil {
		pending.err = ctx.Err()
	}
	q.recommendationMu.Lock()
	defer q.recommendationMu.Unlock()
	if pending.err == nil {
		if len(q.recommendationCache) >= recommendationCacheCapacity {
			q.recommendationCache = nil
		}
		if q.recommendationCache == nil {
			q.recommendationCache = make(map[string]recommendationCacheEntry)
		}
		q.recommendationCache[key] = recommendationCacheEntry{
			states:  pending.states,
			expires: q.clock.Now().Add(recommendationCacheTTL),
		}
	}
	if q.recommendationLoads[key] == pending {
		delete(q.recommendationLoads, key)
	}
	close(pending.done)
}

// recommendationPriceBounds — ceil(0.6*p), floor(1.4*p) без переполнения.
func recommendationPriceBounds(price int64) (int64, int64) {
	low := price/5*3 + (price%5*3+4)/5
	high := int64(math.MaxInt64)
	extra := price/5*2 + price%5*2/5
	if price <= math.MaxInt64-extra {
		high = price + extra
	}
	return low, high
}

func normalizeViewed(viewed []ids.OfferID) ([]ids.OfferID, error) {
	if len(viewed) > MaxViewedOffers {
		return nil, ErrInvalidQuery.WithMessage("viewed допускает не больше 20 предложений")
	}
	result := make([]ids.OfferID, 0, len(viewed))
	seen := make(map[ids.OfferID]bool, len(viewed))
	for _, id := range viewed {
		if parsed, err := ids.ParseOfferID(id.String()); err != nil || parsed != id {
			return nil, ErrInvalidQuery.WithMessage("некорректный viewed")
		}
		if !seen[id] {
			seen[id] = true
			result = append(result, id)
		}
	}
	return result, nil
}

func (q *Queries) homeInterests(
	ctx context.Context,
	request RecommendationRequest,
	filter *ports.RecommendationFilter,
) error {
	if request.BuyerID != "" {
		interests, err := q.interests.Interests(ctx, request.BuyerID)
		if err != nil {
			return err
		}
		filter.Categories = append(filter.Categories, interests.Categories...)
		filter.Excluded = append(filter.Excluded, interests.Purchased...)
	}
	if len(request.Viewed) > 0 {
		categories, err := q.recommendations.ViewedCategories(ctx, request.Viewed)
		if err != nil {
			return err
		}
		filter.Categories = append(filter.Categories, categories...)
		filter.Excluded = append(filter.Excluded, request.Viewed...)
	}
	return nil
}
