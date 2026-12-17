package fake

import (
	"context"
	"maps"
	"slices"
	"sort"

	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type promotionCounterKey struct {
	id       ids.UUID
	day      string
	position int
}

type promotionViewKey struct {
	id    ids.UUID
	event ids.UUID
	kind  string
}

type promotionData struct {
	campaigns  map[ids.UUID]promotion.CampaignState
	placements map[string]promotion.PlacementState
	decisions  map[ids.UUID][]promotion.Decision
	counters   map[promotionCounterKey]promotion.Counter
	views      map[promotionViewKey]bool
}

type promotionRepo struct {
	d            *promotionData
	participants map[ids.TenantID]participant.State
}

func newPromotionData() *promotionData {
	return &promotionData{
		campaigns:  map[ids.UUID]promotion.CampaignState{},
		placements: map[string]promotion.PlacementState{},
		decisions:  map[ids.UUID][]promotion.Decision{},
		counters:   map[promotionCounterKey]promotion.Counter{},
		views:      map[promotionViewKey]bool{},
	}
}

func (d *promotionData) clone() *promotionData {
	result := newPromotionData()
	result.campaigns = maps.Clone(d.campaigns)
	for code, p := range d.placements {
		result.placements[code] = promotion.RestorePlacement(p).State()
	}
	for id, decisions := range d.decisions {
		result.decisions[id] = slices.Clone(decisions)
	}
	result.counters = maps.Clone(d.counters)
	result.views = maps.Clone(d.views)
	return result
}

// SeedPromotionPlacement копирует прайс для изоляции тестового хранилища.
func (s *Store) SeedPromotionPlacement(p promotion.PlacementState) {
	s.read(func(d *data) { d.promotion.placements[p.Code] = promotion.RestorePlacement(p).State() })
}

// SeedPromotion задаёт исходное состояние размещения в тесте.
func (s *Store) SeedPromotion(c promotion.CampaignState) {
	s.read(func(d *data) { d.promotion.campaigns[c.ID] = c })
}

// LockPlacement сериализует проверку ёмкости и запись заявки.
func (r promotionRepo) LockPlacement(ctx context.Context, code string) error {
	_, err := r.Placement(ctx, code)
	return err
}

// Placement читает исходный снимок прайса.
func (r promotionRepo) Placement(_ context.Context, code string) (*promotion.Placement, error) {
	p, ok := r.d.placements[code]
	if !ok {
		return nil, promotion.ErrNotFound
	}
	return promotion.RestorePlacement(p), nil
}

// Placements возвращает прайс с фильтром доступных мест.
func (r promotionRepo) Placements(_ context.Context) ([]promotion.PlacementState, error) {
	result := []promotion.PlacementState{}
	for _, p := range r.d.placements {
		result = append(result, promotion.RestorePlacement(p).State())
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Code < result[j].Code })
	return result, nil
}

// SavePlacement обнаруживает параллельное изменение прайса.
func (r promotionRepo) SavePlacement(_ context.Context, p *promotion.Placement) error {
	state := p.State()
	if current, ok := r.d.placements[state.Code]; !ok || current.Version != p.OriginVersion() {
		return promotion.ErrConflict
	}
	r.d.placements[state.Code] = state
	p.MarkSaved()
	return nil
}

// Get читает размещение с проверкой области доступа.
func (r promotionRepo) Get(_ context.Context, id ids.UUID) (*promotion.Campaign, error) {
	s, ok := r.d.campaigns[id]
	if !ok {
		return nil, promotion.ErrNotFound
	}
	return promotion.RestoreCampaign(s), nil
}

// Save записывает агрегат условно по исходным статусу и версии.
func (r promotionRepo) Save(_ context.Context, c *promotion.Campaign) error {
	s, origin := c.State(), c.Origin()
	current, ok := r.d.campaigns[s.ID]
	if (origin.Version == 0 && ok) ||
		(origin.Version != 0 && (!ok || current.Version != origin.Version || current.Status != origin.Status)) {
		return promotion.ErrConflict
	}
	r.d.campaigns[s.ID] = s
	c.MarkSaved()
	return nil
}

// List возвращает страницу размещений и полное число совпадений.
func (r promotionRepo) List(_ context.Context, f promotion.Filter) ([]promotion.CampaignState, int, error) {
	result := []promotion.CampaignState{}
	for _, s := range r.d.campaigns {
		if (f.ProductID != "" && s.Target.OfferID.Product != f.ProductID) ||
			(f.Status != "" && s.Status != f.Status) || (f.Kind != "" && s.Kind != f.Kind) ||
			(f.TenantID != "" && s.TenantID != f.TenantID) ||
			(f.PlacementCode != "" && s.PlacementCode != f.PlacementCode) ||
			(f.From != "" && s.Period.To < f.From) || (f.To != "" && s.Period.From > f.To) {
			continue
		}
		result = append(result, s)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].ID > result[j].ID
		}
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})
	total := len(result)
	start := min(f.Offset, total)
	end := total
	if f.Limit > 0 {
		end = min(total, start+f.Limit)
	}
	return result[start:end], total, nil
}

// Occupancy считает занятые недели без редактируемого размещения.
func (r promotionRepo) Occupancy(
	_ context.Context,
	s promotion.CampaignState,
	scope promotion.Scope,
	weeks []string,
	exclude ids.UUID,
) ([]promotion.Week, error) {
	result := []promotion.Week{}
	for _, from := range weeks {
		week := promotion.Week{From: from}
		for _, other := range r.d.campaigns {
			if other.ID != exclude && other.PlacementCode == s.PlacementCode && other.Position == s.Position &&
				(scope == promotion.Global || other.Target.CategoryID == s.Target.CategoryID) &&
				promotion.Occupies(other.Status) && other.Period.From <= from && other.Period.To >= from {
				week.Sold++
			}
		}
		result = append(result, week)
	}
	return result, nil
}

// AddDecision добавляет запись аудита в транзакции перехода.
func (r promotionRepo) AddDecision(_ context.Context, id ids.UUID, d promotion.Decision) error {
	r.d.decisions[id] = append(r.d.decisions[id], d)
	return nil
}

// Decisions возвращает журнал в порядке решений.
func (r promotionRepo) Decisions(_ context.Context, id ids.UUID) ([]promotion.Decision, error) {
	return append([]promotion.Decision{}, r.d.decisions[id]...), nil
}

// Count дедуплицирует показ и увеличивает счётчик в одной транзакции.
func (r promotionRepo) CountEvents(
	_ context.Context,
	day string,
	events []promotion.Beacon,
) ([]promotion.CountedBeacon, error) {
	var counted []promotion.CountedBeacon
	for _, event := range events {
		campaign := r.d.campaigns[event.PromotionID]
		if campaign.Status != promotion.Active || day < campaign.Period.From || day > campaign.Period.To {
			continue
		}
		view := promotionViewKey{campaign.ID, event.EventID, event.Kind}
		if r.d.views[view] {
			continue
		}
		key := promotionCounterKey{campaign.ID, day, campaign.Position}
		count := r.d.counters[key]
		count.Day, count.Position = day, campaign.Position
		switch event.Kind {
		case "view":
			count.Impressions++
		case "click":
			count.Clicks++
		default:
			return nil, promotion.ErrInvalid
		}
		r.d.views[view] = true
		r.d.counters[key] = count
		counted = append(counted, promotion.CountedBeacon{
			TenantID:      campaign.TenantID,
			PlacementCode: campaign.PlacementCode,
			Kind:          event.Kind,
		})
	}
	return counted, nil
}

// Stats читает суточные счётчики за указанный период.
func (r promotionRepo) Stats(_ context.Context, id ids.UUID, from, to string) ([]promotion.Counter, error) {
	result := []promotion.Counter{}
	for key, counter := range r.d.counters {
		if key.id == id && (from == "" || key.day >= from) && (to == "" || key.day <= to) {
			result = append(result, counter)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Day == result[j].Day {
			return result[i].Position < result[j].Position
		}
		return result[i].Day < result[j].Day
	})
	return result, nil
}

// Delete повторяет условное удаление PostgreSQL.
func (r promotionRepo) Delete(_ context.Context, c *promotion.Campaign) error {
	current, ok := r.d.campaigns[c.State().ID]
	if !ok || current.Status != promotion.Draft || current.Version != c.Origin().Version {
		return promotion.ErrConflict
	}
	delete(r.d.campaigns, current.ID)
	delete(r.d.decisions, current.ID)
	return nil
}

// Counts считает совпадения без пагинации.
func (r promotionRepo) Counts(ctx context.Context, f promotion.Filter) (map[promotion.Status]int, error) {
	f.Limit, f.Offset = 0, 0
	rows, _, err := r.List(ctx, f)
	result := map[promotion.Status]int{}
	for _, row := range rows {
		result[row.Status]++
	}
	return result, err
}

// Summaries собирает итоги страницы без внешних вызовов.
func (r promotionRepo) Summaries(_ context.Context, campaignIDs []ids.UUID) (map[ids.UUID]promotion.Summary, error) {
	result := map[ids.UUID]promotion.Summary{}
	for _, id := range campaignIDs {
		summary := promotion.Summary{}
		if p, ok := r.participants[r.d.campaigns[id].TenantID]; ok {
			summary.TenantName = p.Name
		}
		for key, row := range r.d.counters {
			if key.id == id {
				summary.Impressions += row.Impressions
				summary.Clicks += row.Clicks
			}
		}
		result[id] = summary
	}
	return result, nil
}

// Traffic агрегирует трафик по дням.
func (r promotionRepo) Traffic(_ context.Context, from, to string) ([]promotion.Counter, error) {
	days := map[string]promotion.Counter{}
	for key, row := range r.d.counters {
		if key.day < from || key.day > to {
			continue
		}
		sum := days[key.day]
		sum.Day = key.day
		sum.Impressions += row.Impressions
		sum.Clicks += row.Clicks
		days[key.day] = sum
	}
	result := []promotion.Counter{}
	for _, row := range days {
		result = append(result, row)
	}
	return result, nil
}

// ReportGroups группирует одинаковые условия отчёта как PostgreSQL.
func (r promotionRepo) ReportGroups(ctx context.Context, from, to string) ([]promotion.ReportGroup, error) {
	rows, _, err := r.List(ctx, promotion.Filter{From: from, To: to})
	groups := map[promotion.CampaignState]int{}
	for _, row := range rows {
		key := promotion.CampaignState{
			PlacementCode: row.PlacementCode,
			Target:        promotion.Target{CategoryID: row.Target.CategoryID},
			Status:        row.Status,
			Period:        row.Period,
			Price:         row.Price,
		}
		groups[key]++
	}
	result := []promotion.ReportGroup{}
	for state, count := range groups {
		result = append(result, promotion.ReportGroup{CampaignState: state, Count: count})
	}
	return result, err
}

func (r promotionRepo) Select(ctx context.Context, q promotion.Selection) ([]promotion.CampaignState, error) {
	all, _, err := r.List(ctx, q.Filter)
	if err != nil {
		return nil, err
	}
	result := []promotion.CampaignState{}
	for _, c := range all {
		if (q.EndBefore != "" && c.Period.To >= q.EndBefore) || c.ID <= q.After ||
			(q.Places != nil && !slices.Contains(q.Places, c.PlacementCode)) ||
			(q.CategoryID != "" && c.Target.CategoryID != q.CategoryID) ||
			(q.Occupying && !promotion.Occupies(c.Status)) {
			continue
		}
		if q.Offers != nil {
			found := false
			for _, offer := range q.Offers {
				found = found || offer == c.Target.OfferID
			}
			if !found {
				continue
			}
		}
		result = append(result, c)
	}
	if q.ByID {
		sort.Slice(result, func(i, j int) bool {
			return result[i].ID < result[j].ID
		})
	}
	if q.Limit > 0 {
		result = result[:min(q.Limit, len(result))]
	}
	return result, nil
}
