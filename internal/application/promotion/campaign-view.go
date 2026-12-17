package promotion

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// CampaignInput содержит параметры создания или правки кампании.
type CampaignInput struct {
	Title         string
	TenantID      ids.TenantID
	Kind          promotion.Kind
	PlacementCode string
	Position      int
	OfferID       string
	CategoryID    string
	SaleID        string
	StoreID       string
	// ShopCategoryID — категория страницы магазина, на которую ведёт баннер.
	ShopCategoryID string
	Creative       promotion.Creative
	Period         promotion.Period
	Marking        promotion.Marking
	From           string
	Weeks          int
	ERIDSupplied   bool
}

// CampaignChanges декодирует поля поверх текущих значений после проверки доступа.
type CampaignChanges func(CampaignInput) (CampaignInput, error)

// PlacementListView содержит перечень размещений и дату для следующей заявки магазина.
type PlacementListView struct {
	Items      []promotion.PlacementState
	NextMonday string
}

// CreateCampaign проверяет параметры и создаёт кампанию.
func (s *Service) CreateCampaign(ctx context.Context, access Access, input CampaignInput) (Campaign, error) {
	state, err := s.campaignState(input, access.TenantID != "")
	if err != nil {
		return Campaign{}, err
	}
	return s.Create(ctx, access, state)
}

// EditCampaign читает текущие поля, применяет правку и сохраняет кампанию по версии.
func (s *Service) EditCampaign(
	ctx context.Context,
	access Access,
	id ids.UUID,
	expectedVersion int64,
	changes CampaignChanges,
) (Campaign, error) {
	current, err := s.Get(ctx, access, id)
	if err != nil {
		return Campaign{}, err
	}
	input := campaignInput(current)
	tenant := access.TenantID != ""
	if tenant {
		input.From = current.Period.From
		input.Weeks, err = s.Weeks(current.Period)
		if err != nil {
			return Campaign{}, err
		}
	}
	input, err = changes(input)
	if err != nil {
		return Campaign{}, err
	}
	state, err := s.campaignState(input, tenant)
	if err != nil {
		return Campaign{}, err
	}
	return s.Edit(ctx, access, id, expectedVersion, state)
}

func campaignInput(current Campaign) CampaignInput {
	return CampaignInput{
		Title:          current.Title,
		TenantID:       current.TenantID,
		Kind:           current.Kind,
		PlacementCode:  current.PlacementCode,
		Position:       current.Position,
		OfferID:        OfferReference(current.Target),
		CategoryID:     current.Target.CategoryID,
		ShopCategoryID: current.Target.ShopCategoryID,
		Creative:       current.Creative,
		Period:         current.Period,
		Marking:        current.Marking,
	}
}

func (s *Service) campaignState(input CampaignInput, tenant bool) (promotion.CampaignState, error) {
	if (tenant && input.ERIDSupplied) || input.Position == 0 {
		return promotion.CampaignState{}, promotion.ErrInvalid
	}
	target, err := campaignTarget(input)
	if err != nil {
		return promotion.CampaignState{}, err
	}
	if tenant {
		input.Kind = promotion.KindOf(input.PlacementCode)
		input.Period, err = s.Period(input.From, input.Weeks)
		if err != nil {
			return promotion.CampaignState{}, err
		}
	}
	if !promotion.IsBanner(input.PlacementCode) {
		// Черновик перенесли с баннера на другое место: его картинки там не нужны.
		input.Creative = promotion.Creative{}
	}
	return promotion.CampaignState{
		Title:         input.Title,
		TenantID:      input.TenantID,
		Kind:          input.Kind,
		PlacementCode: input.PlacementCode,
		Position:      input.Position,
		Target:        target,
		Creative:      input.Creative,
		Period:        input.Period,
		Marking:       input.Marking,
	}, nil
}

// campaignTarget: предмет рекламы задаёт место. Магазин подставит prepare, поэтому товар,
// оставшийся в черновике от прежнего места, здесь отбрасывается.
func campaignTarget(input CampaignInput) (promotion.Target, error) {
	if promotion.PromotesStore(input.PlacementCode) {
		return promotion.Target{CategoryID: input.CategoryID, ShopCategoryID: input.ShopCategoryID}, nil
	}
	id, err := ids.ParseOfferID(input.OfferID)
	return promotion.Target{
		OfferID:    id,
		CategoryID: input.CategoryID,
		SaleID:     input.SaleID,
		StoreID:    input.StoreID,
	}, err
}

// OfferReference возвращает ключ товара для ответа; у рекламы магазина он пуст.
func OfferReference(target promotion.Target) string {
	if target.StoreID != "" {
		return ""
	}
	return target.OfferID.String()
}

// RecordEvents проверяет лимит пачки перед учётом маячков.
func (s *Service) RecordEvents(ctx context.Context, address string, events []promotion.Beacon) error {
	if err := s.AllowEvents(ctx, address, len(events)); err != nil {
		return err
	}
	return s.Events(ctx, events)
}

// PlacementViews читает прайс и дополняет его датой для магазина.
func (s *Service) PlacementViews(ctx context.Context, tenant bool) (PlacementListView, error) {
	placements, err := s.Placements(ctx, tenant)
	if err != nil {
		return PlacementListView{}, err
	}
	result := PlacementListView{Items: placements}
	if tenant {
		result.NextMonday = s.NextMonday()
	}
	return result, nil
}

// ClickThroughRate возвращает долю кликов в процентах для статистики кампании.
func (c Campaign) ClickThroughRate() float64 {
	if c.Summary.Impressions <= 0 {
		return 0
	}
	return 100 * float64(c.Summary.Clicks) / float64(c.Summary.Impressions)
}

// ListCampaigns применяет фильтры, доступные для роли, и возвращает страницу.
func (s *Service) ListCampaigns(ctx context.Context, access Access, filter promotion.Filter) (Page, int, error) {
	if access.TenantID != "" {
		filter.Kind, filter.From, filter.To = "", "", ""
	}
	return s.List(ctx, access, filter)
}
