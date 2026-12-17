package promotion

import (
	"context"
	"errors"
	"slices"
	"time"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/offerview"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Sponsored содержит выбранную карточку и обязательную маркировку.
type Sponsored struct {
	Position    int
	PromotionID ids.UUID
	ERID        string
	Offer       ports.OfferDocument
}

// Event передаёт показ или клик без влияния на органическое ранжирование.
type Event = promotion.Beacon

// Sponsored выбирает рекламу страницы: место, подходящие товары, по одному на позицию.
func (s *Service) Sponsored(ctx context.Context, query ports.OfferQuery) ([]Sponsored, error) {
	// Рекламный подбор не является отправкой пользовательского поиска.
	query.TrackQuery = false
	if query.Offset != 0 || (query.Text == "" && query.CategoryID == "") {
		return []Sponsored{}, nil
	}
	if s.config.Catalog != nil {
		normalized, err := s.config.Catalog.PrepareQuery(ctx, query)
		if err != nil {
			return nil, err
		}
		query = normalized
	}
	if query.Text == "" {
		return s.sponsoredPage(ctx, promotion.CategorySlot, query, nil)
	}
	// Поиск движку дорог: без оплаченных размещений второй запрос выдачи не нужен.
	sold, err := s.searchSold(ctx)
	if err != nil || !sold {
		return []Sponsored{}, err
	}
	relevant, err := s.sponsoredRelevance(ctx, query)
	if err != nil {
		return nil, err
	}
	return s.sponsoredPage(ctx, promotion.SearchSlot, query, relevant)
}

func (s *Service) searchSold(ctx context.Context) (bool, error) {
	day := s.clock.Now().In(s.config.Location).Format(time.DateOnly)
	filter := promotion.Filter{Status: promotion.Active, PlacementCode: promotion.SearchSlot, From: day, To: day}
	sold := false
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		active, err := tx.Promotion().Select(ctx, promotion.Selection{Filter: filter, Limit: 1})
		sold = len(active) > 0
		return err
	})
	return sold, err
}

func (s *Service) sponsoredPage(
	ctx context.Context,
	code string,
	query ports.OfferQuery,
	relevant map[string]ports.OfferDocument,
) ([]Sponsored, error) {
	selection, err := s.sponsoredSelection(code, query.CategoryID, relevant)
	if err != nil {
		return nil, err
	}
	result := []Sponsored{}
	err = s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		all, err := tx.Promotion().Select(ctx, selection)
		if err != nil {
			return err
		}
		states, err := campaignOffers(ctx, tx, all)
		if err != nil {
			return err
		}
		candidates, docs := sponsoredCandidates(code, query, all, states, relevant)
		for _, c := range promotion.Rotate(candidates, s.config.Random) {
			result = append(result, Sponsored{
				Position:    c.Position,
				PromotionID: c.ID,
				ERID:        c.Marking.ERID,
				Offer:       docs[c.ID],
			})
		}
		return nil
	})
	return result, err
}

func (s *Service) sponsoredRelevance(
	ctx context.Context,
	query ports.OfferQuery,
) (map[string]ports.OfferDocument, error) {
	query.Offset, query.Limit = 0, s.config.SearchDepth
	// Рекламному подбору нужны только карточки: фасеты и гистограмма не читаются.
	facets := []ports.FacetCode{}
	query.Facets = &facets
	query.FacetFields = []taxonomy.Attribute{}
	page, err := s.index.Search(ctx, query)
	if err != nil {
		return nil, err
	}
	relevant := make(map[string]ports.OfferDocument, len(page.Items))
	for _, doc := range page.Items {
		relevant[doc.ID] = doc
	}
	return relevant, nil
}

func (s *Service) sponsoredSelection(
	code, category string,
	relevant map[string]ports.OfferDocument,
) (promotion.Selection, error) {
	day := s.clock.Now().In(s.config.Location).Format(time.DateOnly)
	filter := promotion.Filter{Status: promotion.Active, PlacementCode: code, From: day, To: day}
	selection := promotion.Selection{Filter: filter, CategoryID: category}
	if code == promotion.SearchSlot {
		selection.CategoryID = ""
		selection.Offers = make([]ids.OfferID, 0, len(relevant))
		for id := range relevant {
			offer, err := ids.ParseOfferID(id)
			if err != nil {
				return promotion.Selection{}, err
			}
			selection.Offers = append(selection.Offers, offer)
		}
	}
	return selection, nil
}

func sponsoredCandidates(
	code string,
	query ports.OfferQuery,
	all []promotion.CampaignState,
	states map[ids.OfferID]ports.OfferState,
	relevant map[string]ports.OfferDocument,
) ([]promotion.CampaignState, map[ids.UUID]ports.OfferDocument) {
	candidates := []promotion.CampaignState{}
	docs := map[ids.UUID]ports.OfferDocument{}
	for _, c := range all {
		if code == promotion.CategorySlot && c.Target.CategoryID != query.CategoryID {
			continue
		}
		if _, ok := relevant[c.Target.OfferID.String()]; code == promotion.SearchSlot && !ok {
			continue
		}
		doc, ok := campaignOffer(states[c.Target.OfferID], c)
		if !ok {
			continue
		}
		if code == promotion.SearchSlot {
			priced := relevant[c.Target.OfferID.String()]
			doc.Price, doc.BasePrice = priced.Price, priced.BasePrice
		}
		// Закончившийся товар не рекламируется; размещение действует и вернётся с поставкой.
		if !doc.InStock || !matchesFilters(doc, query) {
			continue
		}
		candidates = append(candidates, c)
		docs[c.ID] = doc
	}
	return candidates, docs
}

// matchesFilters держит рекламу в рамках выбора покупателя: магазин, наличие, цена, характеристики.
func matchesFilters(doc ports.OfferDocument, query ports.OfferQuery) bool {
	if len(query.TenantIDs) > 0 && !slices.Contains(query.TenantIDs, doc.TenantID) {
		return false
	}
	if query.InStockSet && doc.InStock != query.InStock {
		return false
	}
	if query.PriceMin != nil && doc.Price < *query.PriceMin || query.PriceMax != nil && doc.Price > *query.PriceMax {
		return false
	}
	for code, filter := range query.Attributes {
		if !offerview.AttributeMatches(doc, code, filter) {
			return false
		}
	}
	return true
}

func currentOffer(ctx context.Context, tx ports.Tx, c promotion.CampaignState) (ports.OfferDocument, bool, error) {
	state, err := tx.Offers().Offer(ctx, c.Target.OfferID.Tenant, c.Target.OfferID.Product)
	if errors.Is(err, catalog.ErrProductNotFound) {
		return ports.OfferDocument{}, false, nil
	}
	if err != nil {
		return ports.OfferDocument{}, false, err
	}
	doc, listed := campaignOffer(state, c)
	return doc, listed, nil
}

func campaignOffer(state ports.OfferState, c promotion.CampaignState) (ports.OfferDocument, bool) {
	if state.Product == nil {
		return ports.OfferDocument{}, false
	}
	doc, ok := appcatalog.Document(state)
	card := state.Product.State().Card.Marketplace
	if card == nil {
		return doc, false
	}
	if card.CategoryID != c.Target.CategoryID {
		// Такой документ не выдаётся: категория нужна только для пояснения остановки.
		doc.CategoryID = card.CategoryID
		return doc, false
	}
	return doc, ok && doc.Listed && doc.CategoryID == c.Target.CategoryID
}

// Events учитывает один маячок один раз независимо от входа и дня доставки.
func (s *Service) Events(ctx context.Context, events []Event) error {
	if len(events) == 0 || len(events) > 50 {
		return promotion.ErrInvalid
	}
	unique := make(map[Event]bool, len(events))
	batch := make([]Event, 0, len(events))
	for _, event := range events {
		if _, err := ids.ParseUUID(string(event.EventID)); err != nil {
			return promotion.ErrInvalid
		}
		if event.Kind != "view" && event.Kind != "click" {
			return promotion.ErrInvalid
		}
		if _, err := ids.ParseUUID(string(event.PromotionID)); err == nil && !unique[event] {
			unique[event] = true
			batch = append(batch, event)
		}
	}
	if len(batch) == 0 {
		return nil
	}
	return s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		day := s.clock.Now().In(s.config.Location).Format(time.DateOnly)
		counted, err := tx.Promotion().CountEvents(ctx, day, batch)
		if err != nil {
			return err
		}
		if s.config.Metrics != nil {
			for _, event := range counted {
				tx.AfterCommit(func() { s.config.Metrics.PromotionEvent(event) })
			}
		}
		return nil
	})
}

func campaignOffers(
	ctx context.Context,
	tx ports.Tx,
	campaigns []promotion.CampaignState,
) (map[ids.OfferID]ports.OfferState, error) {
	keys := make([]ids.OfferID, 0, len(campaigns))
	seen := map[ids.OfferID]bool{}
	for _, c := range campaigns {
		if !promotion.PromotesStore(c.PlacementCode) && !seen[c.Target.OfferID] {
			keys = append(keys, c.Target.OfferID)
			seen[c.Target.OfferID] = true
		}
	}
	result := map[ids.OfferID]ports.OfferState{}
	if len(keys) == 0 {
		return result, nil
	}
	states, err := tx.Offers().Batch(ctx, keys)
	for _, state := range states {
		p := state.Product.State()
		result[ids.OfferID{Tenant: p.TenantID, Product: p.ProductID}] = state
	}
	return result, err
}
