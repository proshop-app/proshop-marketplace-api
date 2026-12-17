package promotion_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	app "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func storesSetup(t *testing.T) environment {
	t.Helper()
	e := setup()
	e.store.SeedPromotionPlacement(promotion.PlacementState{
		Code:         promotion.HomeStores,
		Surface:      promotion.HomeStores,
		Positions:    []int{1},
		Scope:        promotion.Global,
		SlotLimit:    5,
		DefaultPrice: money.FromKopecks(900),
		Active:       true,
		Version:      1,
	})
	e.showStore(t, "t1", true)
	return e
}

func (e environment) showStore(t *testing.T, tenant ids.TenantID, public bool) {
	t.Helper()
	err := e.store.Do(context.Background(), func(ctx context.Context, tx ports.Tx) error {
		return tx.StoreCards().Save(ctx, ports.StoreRecord{
			Header:     ports.ShopHeader{TenantID: tenant, Slug: string(tenant)},
			Card:       ports.ShopCard{TenantID: tenant, Slug: string(tenant), Name: "Магазин"},
			Public:     public,
			PagePublic: public,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
}

func storeInput() app.CampaignInput {
	return app.CampaignInput{
		PlacementCode: promotion.HomeStores,
		Position:      1,
		From:          "2026-11-09",
		Weeks:         2,
		Marking:       promotion.Marking{Advertiser: "Рекламодатель", INN: "1234567890"},
	}
}

func TestStoreCampaignTargetsTheShopItself(t *testing.T) {
	e := storesSetup(t)
	ctx, access := context.Background(), app.Access{TenantID: "t1", Actor: promotion.ActorTenant}
	created, err := e.service.CreateCampaign(ctx, access, storeInput())
	if err != nil {
		t.Fatal(err)
	}
	if created.Target != promotion.StoreTarget("t1") || created.Price.Kopecks() != 1800 {
		t.Fatalf("предмет и цена за две недели: %+v", created.CampaignState)
	}
	submitted := e.decide(t, created.CampaignState, promotion.Submit)
	if submitted.Status != promotion.Review || submitted.Payment.Status != promotion.Held {
		t.Fatalf("заявка магазина: %+v", submitted)
	}
	second, err := e.service.CreateCampaign(ctx, access, storeInput())
	if err != nil {
		t.Fatal(err)
	}
	command := app.Command{Action: promotion.Submit, ExpectedVersion: second.Version}
	if _, err := e.service.Decide(ctx, access, second.ID, command); !errors.Is(err, promotion.ErrAlreadyPromoted) {
		t.Fatalf("второе место в ряду тому же магазину: %v", err)
	}
}

func TestStoreCampaignRequiresVisibleShop(t *testing.T) {
	e := storesSetup(t)
	e.showStore(t, "t1", false)
	access := app.Access{TenantID: "t1", Actor: promotion.ActorTenant}
	_, err := e.service.CreateCampaign(context.Background(), access, storeInput())
	if !errors.Is(err, promotion.ErrStoreNotShown) {
		t.Fatal(err)
	}
}

func TestDraftMovesBetweenOfferAndStorePlacements(t *testing.T) {
	e := storesSetup(t)
	ctx, access := context.Background(), app.Access{TenantID: "t1", Actor: promotion.ActorTenant}
	draft := e.create(t, promotion.CategorySlot)
	edit := func(version int64, code, offer string) app.Campaign {
		t.Helper()
		changes := func(input app.CampaignInput) (app.CampaignInput, error) {
			input.PlacementCode = code
			if offer != "" {
				input.OfferID = offer
			}
			return input, nil
		}
		changed, err := e.service.EditCampaign(ctx, access, draft.ID, version, changes)
		if err != nil {
			t.Fatal(err)
		}
		return changed
	}
	store := edit(draft.Version, promotion.HomeStores, "")
	if store.Target != promotion.StoreTarget("t1") || store.Price.Kopecks() != 900 {
		t.Fatalf("черновик перенесён в ряд магазинов: %+v", store.CampaignState)
	}
	offer := edit(store.Version, promotion.CategorySlot, "t1~p1")
	if offer.Target.StoreID != "" || offer.Target.CategoryID != "c1" {
		t.Fatalf("черновик возвращён товару: %+v", offer.CampaignState)
	}
}

func TestSponsoredStoresShowsOnlyVisibleShops(t *testing.T) {
	e := storesSetup(t)
	ctx := context.Background()
	for i, tenant := range []ids.TenantID{"t1", "t2", "t3", "t4", "t5", "t6", "hidden"} {
		e.showStore(t, tenant, tenant != "hidden")
		e.store.SeedPromotion(promotion.CampaignState{
			ID:            ids.UUID("00000000-0000-0000-0000-00000000000" + string(rune('1'+i))),
			TenantID:      tenant,
			PlacementCode: promotion.HomeStores,
			Position:      1,
			Target:        promotion.StoreTarget(tenant),
			Period:        promotion.Period{From: "2026-11-02", To: "2026-11-08"},
			Marking:       promotion.Marking{ERID: "erid"},
			Status:        promotion.Active,
			Version:       1,
		})
	}
	row := app.NewStoreRow(e.store, e.clock, fake.Random{}, time.UTC)
	rows, err := row.Sponsored(ctx)
	if err != nil || len(rows) != promotion.HomeStoresRow {
		t.Fatal(rows, err)
	}
	seen := map[ids.TenantID]bool{}
	for _, row := range rows {
		if row.Shop.TenantID == "hidden" || row.ERID != "erid" || seen[row.Shop.TenantID] {
			t.Fatalf("ряд магазинов: %+v", rows)
		}
		seen[row.Shop.TenantID] = true
	}
	e.clock.Advance(7 * 24 * time.Hour)
	if rows, err := row.Sponsored(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("показ после конца недели: %+v %v", rows, err)
	}
}

func TestTickStopsOnlyDisconnectedStore(t *testing.T) {
	e := storesSetup(t)
	ctx := context.Background()
	active := promotion.CampaignState{
		ID:            "00000000-0000-0000-0000-000000000001",
		TenantID:      "t1",
		PlacementCode: promotion.HomeStores,
		Position:      1,
		Target:        promotion.StoreTarget("t1"),
		Period:        promotion.Period{From: "2026-11-02", To: "2026-11-08"},
		Status:        promotion.Active,
		Version:       1,
	}
	e.store.SeedPromotion(active)
	status := func() promotion.Status {
		t.Helper()
		if err := e.service.Tick(ctx); err != nil {
			t.Fatal(err)
		}
		campaign, err := e.service.Get(ctx, app.Access{Actor: promotion.ActorOperator}, active.ID)
		if err != nil {
			t.Fatal(err)
		}
		return campaign.Status
	}
	e.showStore(t, "t1", false)
	if got := status(); got != promotion.Active {
		t.Fatalf("временно скрытый магазин: %s", got)
	}
	e.store.SeedParticipant(participant.State{
		TenantID: "t1",
		Slug:     "t1",
		Name:     "Магазин",
		Stage:    participant.StageDisconnected,
		Version:  2,
	})
	if got := status(); got != promotion.Stopped {
		t.Fatalf("отключённый магазин: %s", got)
	}
}
