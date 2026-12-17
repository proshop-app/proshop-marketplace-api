// Package promotion выполняет сценарии продвижения через транзакционные порты.
package promotion

import (
	"context"
	"errors"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/offerview"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// Config передаёт календарь, ротацию и внешние зависимости без чтения окружения.
type Config struct {
	Catalog         ports.OfferQueryPreparer
	Location        *time.Location
	SearchDepth     int
	Random          promotion.Random
	Metrics         ports.PromotionMetrics
	Limiter         ports.BatchRateLimiter
	EventsPerMinute int
	// Payments пуст, когда консоль не подключена: заявки можно готовить, но не отправить.
	Payments *Payments
}

// Service связывает изменения продвижения одной транзакцией.
type Service struct {
	uow    ports.UnitOfWork
	clock  ports.Clock
	ids    ports.IDs
	index  ports.OfferIndex
	config Config
	// journal пишет решения с теми же метриками, что и расчёты.
	journal journal
}

// Command защищает решение ожидаемой версией размещения.
type Command struct {
	Action          promotion.Action
	ExpectedVersion int64
	Note            string
	ERID            string
	// RefundUnused — остановка не по вине магазина: недели без показа возвращаются на счёт.
	RefundUnused bool
}

// Access ограничивает машинный API одним магазином.
type Access struct {
	TenantID ids.TenantID
	Actor    string
}

// NewService получает зависимости через порты.
func NewService(
	uow ports.UnitOfWork,
	clock ports.Clock,
	identities ports.IDs,
	index ports.OfferIndex,
	config Config,
) *Service {
	if config.Random == nil {
		panic("promotion: необходим Random")
	}
	return &Service{
		uow:     uow,
		clock:   clock,
		ids:     identities,
		index:   index,
		config:  config,
		journal: journal{metrics: config.Metrics},
	}
}

// prepare подставляет предмет рекламы и цену из прайса до проверки заявки.
func (s *Service) prepare(ctx context.Context, tx ports.Tx, input *promotion.CampaignState) error {
	target := prepareOffer
	if promotion.PromotesStore(input.PlacementCode) {
		target = prepareStore
	}
	if err := target(ctx, tx, input); err != nil {
		return err
	}
	if input.Status != "" && input.Status != promotion.Draft {
		return nil
	}
	p, err := tx.Promotion().Placement(ctx, input.PlacementCode)
	if err != nil {
		return err
	}
	weeks, err := input.Period.Weeks(s.config.Location)
	if err != nil {
		return err
	}
	input.Price, err = p.Quote(input.Position, len(weeks))
	return err
}

func prepareStore(ctx context.Context, tx ports.Tx, input *promotion.CampaignState) error {
	requested := input.Target
	input.Target = promotion.StoreTarget(input.TenantID)
	if promotion.IsBanner(input.PlacementCode) {
		input.Target.ShopCategoryID = requested.ShopCategoryID
	}
	if input.PlacementCode == promotion.CategoryBanner {
		input.Target.CategoryID = requested.CategoryID
	}
	if err := checkStoreShown(ctx, tx, input.TenantID); err != nil {
		return err
	}
	return checkShopCategories(ctx, tx, input.TenantID, input.Target)
}

func prepareOffer(ctx context.Context, tx ports.Tx, input *promotion.CampaignState) error {
	if input.Target.OfferID.Tenant != input.TenantID {
		return promotion.ErrNotFound
	}
	offer, err := tx.Offers().Offer(ctx, input.TenantID, input.Target.OfferID.Product)
	if errors.Is(err, catalog.ErrProductNotFound) {
		return promotion.ErrNotFound
	}
	if err != nil {
		return err
	}
	doc, ok := offerview.Document(offer)
	if !ok || !doc.Listed {
		return promotion.ErrInvalid
	}
	card := offer.Product.State().Card.Marketplace
	if card == nil || card.CategoryID == "" {
		return promotion.ErrOfferWithoutCategory
	}
	input.Target.CategoryID = card.CategoryID
	return nil
}

// Create проверяет публикацию и фиксирует цену из прайса в черновике.
func (s *Service) Create(
	ctx context.Context,
	access Access,
	input promotion.CampaignState,
) (Campaign, error) {
	var result Campaign
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		if access.TenantID != "" {
			input.TenantID = access.TenantID
		}
		if access.TenantID != "" && input.Marking.ERID != "" {
			return promotion.ErrInvalid
		}
		input.Status = promotion.Draft
		if err := s.prepare(ctx, tx, &input); err != nil {
			return err
		}
		input.ID = s.ids.NewUUID()
		campaign, err := promotion.NewCampaign(input, s.clock.Now(), s.config.Location)
		if err != nil {
			return err
		}
		if err := tx.Promotion().Save(ctx, campaign); err != nil {
			return err
		}
		result, err = campaignView(ctx, tx, campaign.State())
		return err
	})
	return result, err
}

func owned(ctx context.Context, tx ports.Tx, access Access, id ids.UUID) (*promotion.Campaign, error) {
	c, err := tx.Promotion().Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if access.TenantID != "" && c.State().TenantID != access.TenantID {
		return nil, promotion.ErrNotFound
	}
	return c, nil
}

func (s *Service) capacity(ctx context.Context, tx ports.Tx, state promotion.CampaignState) error {
	if err := tx.Promotion().LockPlacement(ctx, state.PlacementCode); err != nil {
		return err
	}
	p, err := tx.Promotion().Placement(ctx, state.PlacementCode)
	if err != nil {
		return err
	}
	if !p.State().Active {
		return promotion.ErrInvalid
	}
	weeks, err := state.Period.Weeks(s.config.Location)
	if err != nil {
		return err
	}
	occupancy, err := tx.Promotion().Occupancy(ctx, state, p.State().Scope, weeks, state.ID)
	if err != nil {
		return err
	}
	if err := promotion.CheckCapacity(occupancy, p.State().SlotLimit); err != nil {
		return err
	}
	return notPromotedYet(ctx, tx, state)
}

// notPromotedYet не даёт оплатить то же место дважды одним товаром или магазином: на странице
// он показывается один раз, и вторая оплата осталась бы без показов.
func notPromotedYet(ctx context.Context, tx ports.Tx, state promotion.CampaignState) error {
	category := ""
	if promotion.PromotesStore(state.PlacementCode) {
		// Баннер в другой категории — другое место.
		category = state.Target.CategoryID
	}
	same, err := tx.Promotion().Select(ctx, promotion.Selection{
		CategoryID: category,
		Filter: promotion.Filter{
			TenantID:      state.TenantID,
			ProductID:     state.Target.OfferID.Product,
			PlacementCode: state.PlacementCode,
			From:          state.Period.From,
			To:            state.Period.To,
		},
		Occupying: true,
		Limit:     2,
	})
	if err != nil {
		return err
	}
	for _, other := range same {
		if other.ID == state.ID {
			continue
		}
		if promotion.PromotesStore(state.PlacementCode) {
			return promotion.ErrAlreadyPromoted.WithMessage("Магазин уже продвигается на этом месте в выбранные недели")
		}
		return promotion.ErrAlreadyPromoted
	}
	return nil
}

// Edit проверяет редактируемое состояние до изменения агрегата.
func (s *Service) Edit(
	ctx context.Context,
	access Access,
	id ids.UUID,
	expected int64,
	input promotion.CampaignState,
) (Campaign, error) {
	var result Campaign
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		c, err := owned(ctx, tx, access, id)
		if err != nil {
			return err
		}
		if expected != c.State().Version {
			return promotion.ErrConflict
		}
		if access.TenantID != "" && c.State().Status != promotion.Draft {
			return promotion.ErrConflict
		}
		input.TenantID = c.State().TenantID
		input.Status = c.State().Status
		input.Price = c.State().Price
		if access.TenantID != "" && input.Marking.ERID != "" {
			return promotion.ErrInvalid
		}
		if err := s.prepare(ctx, tx, &input); err != nil {
			return err
		}
		changed, err := c.Edit(input, s.clock.Now(), s.config.Location)
		if err != nil {
			return err
		}
		if changed {
			if promotion.Occupies(c.State().Status) {
				if err := s.capacity(ctx, tx, c.State()); err != nil {
					return err
				}
			}
			if err := tx.Promotion().Save(ctx, c); err != nil {
				return err
			}
		}
		result, err = campaignView(ctx, tx, c.State())
		return err
	})
	return result, err
}

// Decide проверяет переход, фиксирует решение и сразу ведёт деньги заявки на счёте.
func (s *Service) Decide(
	ctx context.Context,
	access Access,
	id ids.UUID,
	command Command,
) (Campaign, error) {
	var result Campaign
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		c, err := owned(ctx, tx, access, id)
		if err != nil {
			return err
		}
		if err := checkCommand(access, c.State(), command); err != nil {
			return err
		}
		if err := s.checkPlace(ctx, tx, c.State(), command.Action); err != nil {
			return err
		}
		changed, err := s.rule(c, access, command)
		if err != nil {
			return err
		}
		if changed != nil {
			if err := s.journal.save(ctx, tx, *changed); err != nil {
				return err
			}
		}
		result, err = campaignView(ctx, tx, c.State())
		return err
	})
	if err != nil || !result.Payment.Unsettled() || s.config.Payments == nil {
		return result, err
	}
	return s.config.Payments.settled(ctx, result)
}

func checkCommand(access Access, state promotion.CampaignState, command Command) error {
	if state.Version != command.ExpectedVersion {
		return promotion.ErrConflict
	}
	if access.TenantID != "" && command.Action != promotion.Submit &&
		command.Action != promotion.Stop && command.Action != promotion.Revise {
		return promotion.ErrActionUnsupported
	}
	return nil
}

// checkPlace проверяет готовность магазина и товара к отправке и занимает место под заявку.
func (s *Service) checkPlace(
	ctx context.Context,
	tx ports.Tx,
	state promotion.CampaignState,
	action promotion.Action,
) error {
	if action != promotion.Submit && action != promotion.Approve {
		return nil
	}
	if action == promotion.Submit {
		if err := s.checkSubmission(ctx, tx, state); err != nil {
			return err
		}
	}
	if err := state.Marking.Validate(true); err != nil {
		return err
	}
	return s.capacity(ctx, tx, state)
}

func (s *Service) checkSubmission(ctx context.Context, tx ports.Tx, state promotion.CampaignState) error {
	if s.config.Payments == nil {
		return promotion.ErrPaymentDisabled
	}
	p, err := tx.Participants().Get(ctx, state.TenantID)
	if err != nil {
		return err
	}
	if !p.CardReady() {
		return promotion.ErrCardNotReady
	}
	if state.Status != promotion.Draft {
		return nil
	}
	if err := state.Period.ValidateStart(s.clock.Now(), s.config.Location); err != nil {
		return err
	}
	if promotion.PromotesStore(state.PlacementCode) {
		return checkStoreShown(ctx, tx, state.TenantID)
	}
	_, listed, err := currentOffer(ctx, tx, state)
	if err != nil {
		return err
	}
	if !listed {
		return promotion.ErrInvalid
	}
	return nil
}

// rule применяет решение к заявке; повтор решения возвращает nil.
func (s *Service) rule(c *promotion.Campaign, access Access, command Command) (*transition, error) {
	now, before := s.clock.Now().In(s.config.Location), c.State()
	ruling := promotion.Ruling{
		Note: command.Note,
		ERID: command.ERID,
		// Магазин, остановивший свою рекламу, денег не возвращает.
		RefundUnused: command.RefundUnused && access.TenantID == "",
	}
	if ruling.ERID == "" {
		ruling.ERID = before.Marking.ERID
	}
	if command.Action == promotion.Submit {
		ruling.Hold = s.ids.NewUUID()
	}
	changed, err := c.Decide(command.Action, ruling, now)
	if err != nil || !changed {
		return nil, err
	}
	return &transition{
		campaign: c,
		before:   before.Status,
		decision: promotion.Decision{
			At:     now,
			Actor:  access.Actor,
			Action: command.Action,
			Note:   command.Note,
		},
	}, nil
}

// ConfigurePlacement сериализует правку прайса с резервированием слотов.
func (s *Service) ConfigurePlacement(
	ctx context.Context,
	code string,
	limit int,
	price money.Money,
	prices map[int]money.Money,
	active bool,
	expectedVersion int64,
) (promotion.PlacementState, error) {
	var result promotion.PlacementState
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		if err := tx.Promotion().LockPlacement(ctx, code); err != nil {
			return err
		}
		p, err := tx.Promotion().Placement(ctx, code)
		if err != nil {
			return err
		}
		if p.State().Version != expectedVersion {
			return promotion.ErrConflict
		}
		changed, err := p.Configure(limit, price, prices, active)
		if err != nil {
			return err
		}
		if changed {
			if err := tx.Promotion().SavePlacement(ctx, p); err != nil {
				return err
			}
		}
		result = p.State()
		return nil
	})
	return result, err
}
