package promotion

import (
	"context"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const promotionTickBatch = 200

// subjects — предметы рекламы одной пачки: товары и сами магазины.
type subjects struct {
	offers map[ids.OfferID]ports.OfferState
	stores map[ids.TenantID]*participant.Participant
}

// Tick выбирает только живые размещения; просроченная очередь освобождает резерв.
func (s *Service) Tick(ctx context.Context) error {
	day := s.clock.Now().In(s.config.Location).Format(time.DateOnly)
	for _, status := range []promotion.Status{promotion.Active, promotion.Approved, promotion.Review} {
		selection := promotion.Selection{
			Filter: promotion.Filter{Status: status},
			Limit:  promotionTickBatch,
			ByID:   true,
		}
		if status == promotion.Review {
			selection.EndBefore = day
		}
		for {
			next, err := s.tickPage(ctx, selection)
			if err != nil {
				return err
			}
			if next == "" {
				break
			}
			selection.After = next
		}
	}
	return nil
}

func (s *Service) tickPage(ctx context.Context, selection promotion.Selection) (ids.UUID, error) {
	var next ids.UUID
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		all, err := tx.Promotion().Select(ctx, selection)
		if err != nil {
			return err
		}
		current := make([]promotion.CampaignState, 0, len(all))
		day := s.clock.Now().In(s.config.Location).Format(time.DateOnly)
		for _, state := range all {
			if state.Period.To >= day {
				current = append(current, state)
			}
		}
		subjects, err := readSubjects(ctx, tx, current)
		if err != nil {
			return err
		}
		for _, state := range all {
			if err := s.tickCampaign(ctx, tx, state, subjects); err != nil {
				return err
			}
		}
		if len(all) == selection.Limit {
			next = all[len(all)-1].ID
		}
		return nil
	})
	return next, err
}

func (s *Service) tickCampaign(
	ctx context.Context,
	tx ports.Tx,
	state promotion.CampaignState,
	subjects subjects,
) error {
	now := s.clock.Now().In(s.config.Location)
	campaign := promotion.RestoreCampaign(state)
	action, ruling := tickDecision(state, subjects, now)
	var changed bool
	var err error
	if action == promotion.Stop {
		changed, err = campaign.Decide(action, ruling, now)
	} else {
		changed = campaign.Tick(now, s.config.Location)
	}
	if err != nil || !changed {
		return err
	}
	return s.journal.save(ctx, tx, transition{
		campaign: campaign,
		before:   state.Status,
		decision: promotion.Decision{
			At:     now,
			Actor:  promotion.ActorSystem,
			Action: action,
			Note:   ruling.Note,
		},
	})
}

// tickDecision выбирает переход по сроку. Снятый с продажи товар — решение магазина, поэтому
// деньги не возвращаются; просроченная проверка и смена категории — не его вина.
func tickDecision(
	state promotion.CampaignState,
	subjects subjects,
	now time.Time,
) (promotion.Action, promotion.Ruling) {
	if now.Format(time.DateOnly) > state.Period.To {
		if state.Status == promotion.Active {
			return promotion.Finish, promotion.Ruling{}
		}
		return promotion.Stop, promotion.Ruling{Note: "период прошёл без решения", RefundUnused: true}
	}
	if promotion.PromotesStore(state.PlacementCode) {
		return storeDecision(subjects.stores[state.TenantID])
	}
	doc, listed := campaignOffer(subjects.offers[state.Target.OfferID], state)
	switch {
	case listed:
		return promotion.Activate, promotion.Ruling{}
	case doc.CategoryID != "" && doc.CategoryID != state.Target.CategoryID:
		return promotion.Stop, promotion.Ruling{Note: "категория товара изменилась", RefundUnused: true}
	default:
		return promotion.Stop, promotion.Ruling{Note: "товар больше не опубликован"}
	}
}

// storeDecision останавливает рекламу только отключённого магазина. Временно пустая витрина или
// приостановка показа размещение не прекращают: остановка необратима.
func storeDecision(store *participant.Participant) (promotion.Action, promotion.Ruling) {
	if store == nil || !store.Enabled() {
		return promotion.Stop, promotion.Ruling{Note: "магазин отключён от площадки"}
	}
	return promotion.Activate, promotion.Ruling{}
}

// readSubjects читает товары и магазины пачки двумя запросами независимо от её размера.
func readSubjects(ctx context.Context, tx ports.Tx, campaigns []promotion.CampaignState) (subjects, error) {
	offers, err := campaignOffers(ctx, tx, campaigns)
	if err != nil {
		return subjects{}, err
	}
	tenants := []ids.TenantID{}
	for _, campaign := range campaigns {
		if promotion.PromotesStore(campaign.PlacementCode) {
			tenants = append(tenants, campaign.TenantID)
		}
	}
	if len(tenants) == 0 {
		return subjects{offers: offers}, nil
	}
	stores, err := tx.Participants().Batch(ctx, tenants)
	return subjects{offers: offers, stores: stores}, err
}
