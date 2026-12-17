//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/pgtest"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func storedBanner(id ids.UUID, code, category string) promotion.CampaignState {
	const name = "-0b0a3c1e-4d55-4b6a-9b0e-1f2a3b4c5d6e|1765965600000.webp"
	target := promotion.StoreTarget("t1")
	target.CategoryID, target.ShopCategoryID = category, "c2"
	return promotion.CampaignState{
		ID:            id,
		TenantID:      "t1",
		Kind:          promotion.Banner,
		PlacementCode: code,
		Position:      1,
		Target:        target,
		Creative: promotion.Creative{
			Desktop: "t1/marketplace/banner-2880x576" + name,
			Phone:   "t1/marketplace/banner-1170x450" + name,
		},
		Period: promotion.Period{From: "2026-11-09", To: "2026-11-15"},
		Price:  money.FromKopecks(700),
	}
}

func TestPromotionBannersStorage(t *testing.T) {
	ctx := context.Background()
	uow := postgres.NewUnitOfWork(pgtest.Pool(t))
	now := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	banners := []promotion.CampaignState{
		storedBanner("00000000-0000-0000-0000-000000000001", promotion.HomeTopBanner, ""),
		storedBanner("00000000-0000-0000-0000-000000000002", promotion.HomeFeedBanner, ""),
		storedBanner("00000000-0000-0000-0000-000000000003", promotion.CategoryBanner, "c1"),
	}
	inTx := func(work func(context.Context, ports.Tx) error) {
		t.Helper()
		if err := uow.Do(ctx, work); err != nil {
			t.Fatal(err)
		}
	}
	for _, banner := range banners {
		inTx(func(ctx context.Context, tx ports.Tx) error {
			campaign, err := promotion.NewCampaign(banner, now, time.UTC)
			if err != nil {
				return err
			}
			return tx.Promotion().Save(ctx, campaign)
		})
	}
	selected := func(places []string, category string) []ids.UUID {
		t.Helper()
		result := []ids.UUID{}
		inTx(func(ctx context.Context, tx ports.Tx) error {
			rows, err := tx.Promotion().Select(ctx, promotion.Selection{Places: places, CategoryID: category})
			for _, row := range rows {
				result = append(result, row.ID)
			}
			return err
		})
		slices.Sort(result)
		return result
	}
	if got := selected(promotion.HomeBanners(), ""); !slices.Equal(got, []ids.UUID{banners[0].ID, banners[1].ID}) {
		t.Fatalf("баннеры главной: %v", got)
	}
	if got := selected([]string{promotion.CategoryBanner}, "c1"); !slices.Equal(got, []ids.UUID{banners[2].ID}) {
		t.Fatalf("баннер категории: %v", got)
	}
	if got := selected([]string{promotion.CategoryBanner}, "c9"); len(got) != 0 {
		t.Fatalf("чужая категория: %v", got)
	}
	inTx(func(ctx context.Context, tx ports.Tx) error {
		stored, err := tx.Promotion().Get(ctx, banners[2].ID)
		if err != nil {
			return err
		}
		if state := stored.State(); state.Creative != banners[2].Creative || state.Target != banners[2].Target {
			t.Errorf("баннер прочитан иначе: %+v", state)
		}
		return nil
	})
}

func TestStoreCardCategoriesSkipEmpty(t *testing.T) {
	ctx := context.Background()
	uow := postgres.NewUnitOfWork(pgtest.Pool(t))
	seedRecommendationTenant(t, uow, "t1")
	err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		if err := tx.StoreCards().Save(ctx, ports.StoreRecord{
			Header: ports.ShopHeader{TenantID: "t1", Slug: "t1"},
			Card:   ports.ShopCard{TenantID: "t1", Slug: "t1"},
			Summary: ports.StoreSummary{CategoryCounts: map[string]ports.StoreCategory{
				"c1": {ID: "c1", Name: "Категория 1", Count: 3},
				"c2": {ID: "c2", Name: "Категория 2", Count: 5},
				"c3": {ID: "c3", Name: "Без товаров"},
			}},
		}); err != nil {
			return err
		}
		categories, err := tx.StoreCards().Categories(ctx, "t1")
		if err != nil {
			return err
		}
		if len(categories) != 2 || categories[0].ID != "c2" || categories[1].Count != 3 {
			t.Errorf("категории магазина: %+v", categories)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
