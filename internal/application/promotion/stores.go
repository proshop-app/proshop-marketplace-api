package promotion

import (
	"context"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// SponsoredStore содержит карточку магазина рекламного ряда и обязательную маркировку.
type SponsoredStore struct {
	PromotionID ids.UUID
	ERID        string
	Shop        ports.ShopCard
}

// StoreRow собирает рекламный ряд магазинов под «Топ магазинов» главной.
type StoreRow struct {
	uow      ports.UnitOfWork
	clock    ports.Clock
	random   promotion.Random
	location *time.Location
}

// NewStoreRow получает календарь площадки и генератор ротации.
func NewStoreRow(uow ports.UnitOfWork, clock ports.Clock, random promotion.Random, location *time.Location) *StoreRow {
	return &StoreRow{uow: uow, clock: clock, random: random, location: location}
}

// Sponsored возвращает магазины ряда в случайном порядке; непроданные места не заполняются.
func (s *StoreRow) Sponsored(ctx context.Context) ([]SponsoredStore, error) {
	result := []SponsoredStore{}
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		day := s.clock.Now().In(s.location).Format(time.DateOnly)
		active, err := tx.Promotion().Select(ctx, promotion.Selection{Filter: promotion.Filter{
			Status:        promotion.Active,
			PlacementCode: promotion.HomeStores,
			From:          day,
			To:            day,
		}})
		if err != nil || len(active) == 0 {
			return err
		}
		shown, cards, err := shownStores(ctx, tx, active)
		if err != nil {
			return err
		}
		for _, c := range promotion.PickStores(shown, promotion.HomeStoresRow, s.random) {
			result = append(result, SponsoredStore{
				PromotionID: c.ID,
				ERID:        c.Marking.ERID,
				Shop:        cards[c.TenantID],
			})
		}
		return nil
	})
	return result, err
}

// shownStores оставляет размещения магазинов, которые сейчас видны покупателю. Скрытый магазин
// пропускается без остановки размещения: он вернётся в ряд, как только снова станет виден.
func shownStores(
	ctx context.Context,
	tx ports.Tx,
	campaigns []promotion.CampaignState,
) ([]promotion.CampaignState, map[ids.TenantID]ports.ShopCard, error) {
	tenants := make([]ids.TenantID, len(campaigns))
	for i, campaign := range campaigns {
		tenants[i] = campaign.TenantID
	}
	public, err := tx.StoreCards().BatchPublic(ctx, tenants)
	if err != nil {
		return nil, nil, err
	}
	cards := make(map[ids.TenantID]ports.ShopCard, len(public))
	for _, card := range public {
		cards[card.TenantID] = card
	}
	shown := make([]promotion.CampaignState, 0, len(public))
	for _, campaign := range campaigns {
		if _, ok := cards[campaign.TenantID]; ok {
			shown = append(shown, campaign)
		}
	}
	return shown, cards, nil
}

func checkStoreShown(ctx context.Context, tx ports.Tx, tenant ids.TenantID) error {
	cards, err := tx.StoreCards().BatchPublic(ctx, []ids.TenantID{tenant})
	if err != nil {
		return err
	}
	if len(cards) == 0 {
		return promotion.ErrStoreNotShown
	}
	return nil
}
