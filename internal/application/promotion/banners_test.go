package promotion_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	app "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func testCreative(tenant string) promotion.Creative {
	const name = "-0b0a3c1e-4d55-4b6a-9b0e-1f2a3b4c5d6e|1765965600000.webp"
	return promotion.Creative{
		Desktop: tenant + "/marketplace/banner-2880x576" + name,
		Phone:   tenant + "/marketplace/banner-1170x450" + name,
	}
}

func bannersSetup(t *testing.T) environment {
	t.Helper()
	e := setup()
	for _, code := range []string{promotion.HomeTopBanner, promotion.HomeFeedBanner, promotion.CategoryBanner} {
		scope := promotion.Global
		if code == promotion.CategoryBanner {
			scope = promotion.Category
		}
		e.store.SeedPromotionPlacement(promotion.PlacementState{
			Code:         code,
			Surface:      code,
			Positions:    []int{1},
			Scope:        scope,
			SlotLimit:    2,
			DefaultPrice: money.FromKopecks(900),
			Active:       true,
			Version:      1,
		})
	}
	e.showBannerStore(t, "t1")
	return e
}

func (e environment) showBannerStore(t *testing.T, tenant ids.TenantID) {
	t.Helper()
	err := e.store.Do(context.Background(), func(ctx context.Context, tx ports.Tx) error {
		return tx.StoreCards().Save(ctx, ports.StoreRecord{
			Header:     ports.ShopHeader{TenantID: tenant, Slug: string(tenant)},
			Card:       ports.ShopCard{TenantID: tenant, Slug: string(tenant), Name: "Магазин"},
			Public:     true,
			PagePublic: true,
			Summary: ports.StoreSummary{CategoryCounts: map[string]ports.StoreCategory{
				"c1": {ID: "c1", Name: "Категория 1", Count: 3},
				"c2": {ID: "c2", Name: "Категория 2", Count: 5},
				"c3": {ID: "c3", Name: "Без товаров"},
			}},
		})
	})
	if err != nil {
		t.Fatal(err)
	}
}

func bannerInput(code string) app.CampaignInput {
	input := storeInput()
	input.PlacementCode = code
	input.Creative = testCreative("t1")
	return input
}

func TestBannerCampaignGoesThroughModeration(t *testing.T) {
	e := bannersSetup(t)
	ctx, access := context.Background(), app.Access{TenantID: "t1", Actor: promotion.ActorTenant}
	input := bannerInput(promotion.HomeTopBanner)
	input.ShopCategoryID, input.CategoryID = "c2", "c1"
	created, err := e.service.CreateCampaign(ctx, access, input)
	if err != nil {
		t.Fatal(err)
	}
	target := promotion.StoreTarget("t1")
	target.ShopCategoryID = "c2"
	if created.Kind != promotion.Banner || created.Target != target || created.Creative != input.Creative {
		t.Fatalf("баннер главной: %+v", created.CampaignState)
	}
	submitted := e.decide(t, created.CampaignState, promotion.Submit)
	if submitted.Status != promotion.Review {
		t.Fatalf("баннер показывается только после проверки: %s", submitted.Status)
	}
	replace := func(input app.CampaignInput) (app.CampaignInput, error) {
		input.Creative.Desktop = "t1/marketplace/banner-2880x576-11111111-1111-1111-1111-111111111111|1.webp"
		return input, nil
	}
	for name, editor := range map[string]app.Access{"магазин": access, "оператор": {Actor: promotion.ActorOperator}} {
		if _, err := e.service.EditCampaign(ctx, editor, created.ID, submitted.Version, replace); err == nil {
			t.Errorf("%s подменил картинку на проверке", name)
		}
	}
}

func TestBannerRejectsWrongSizeAndForeignCategory(t *testing.T) {
	e := bannersSetup(t)
	ctx, access := context.Background(), app.Access{TenantID: "t1", Actor: promotion.ActorTenant}
	noCreative := func(input *app.CampaignInput) { input.Creative = promotion.Creative{} }
	emptyPage := func(input *app.CampaignInput) { input.ShopCategoryID = "c3" }
	foreignPlace := func(input *app.CampaignInput) { input.CategoryID = "c9" }
	asIs := func(*app.CampaignInput) {}
	for name, test := range map[string]struct {
		code   string
		change func(*app.CampaignInput)
		want   error
	}{
		"нет картинок":                {promotion.HomeTopBanner, noCreative, promotion.ErrCreativeSize},
		"пустая категория страницы":   {promotion.HomeFeedBanner, emptyPage, promotion.ErrShopCategoryUnknown},
		"чужая категория показа":      {promotion.CategoryBanner, foreignPlace, promotion.ErrShopCategoryUnknown},
		"категория показа не выбрана": {promotion.CategoryBanner, asIs, promotion.ErrBannerCategoryRequired},
	} {
		input := bannerInput(test.code)
		test.change(&input)
		if _, err := e.service.CreateCampaign(ctx, access, input); !errors.Is(err, test.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestBannerOncePerCategory(t *testing.T) {
	e := bannersSetup(t)
	ctx, access := context.Background(), app.Access{TenantID: "t1", Actor: promotion.ActorTenant}
	submit := func(category string) error {
		t.Helper()
		input := bannerInput(promotion.CategoryBanner)
		input.CategoryID = category
		created, err := e.service.CreateCampaign(ctx, access, input)
		if err != nil {
			t.Fatal(err)
		}
		_, err = e.service.Decide(ctx, access, created.ID, app.Command{
			Action:          promotion.Submit,
			ExpectedVersion: created.Version,
		})
		return err
	}
	if err := submit("c1"); err != nil {
		t.Fatal(err)
	}
	if err := submit("c2"); err != nil {
		t.Fatalf("другая категория — другое место: %v", err)
	}
	if err := submit("c1"); !errors.Is(err, promotion.ErrAlreadyPromoted) {
		t.Fatalf("второй баннер в той же категории: %v", err)
	}
}

func TestDraftLosesCreativeOutsideBanner(t *testing.T) {
	e := bannersSetup(t)
	ctx, access := context.Background(), app.Access{TenantID: "t1", Actor: promotion.ActorTenant}
	draft, err := e.service.CreateCampaign(ctx, access, bannerInput(promotion.HomeTopBanner))
	if err != nil {
		t.Fatal(err)
	}
	toOffer := func(input app.CampaignInput) (app.CampaignInput, error) {
		input.PlacementCode, input.OfferID = promotion.CategorySlot, "t1~p1"
		return input, nil
	}
	offer, err := e.service.EditCampaign(ctx, access, draft.ID, draft.Version, toOffer)
	if err != nil {
		t.Fatal(err)
	}
	if offer.Creative != (promotion.Creative{}) || offer.Kind != promotion.SponsoredSlot {
		t.Fatalf("черновик перенесён на товар: %+v", offer.CampaignState)
	}
}

func TestBannerBoardShowsHomeAndCategory(t *testing.T) {
	e := bannersSetup(t)
	ctx := context.Background()
	e.showBannerStore(t, "t2")
	e.showStore(t, "hidden", false)
	seed := func(id, tenant, code, category string) {
		target := promotion.StoreTarget(ids.TenantID(tenant))
		target.CategoryID, target.ShopCategoryID = category, "c1"
		e.store.SeedPromotion(promotion.CampaignState{
			ID:            ids.UUID(id),
			TenantID:      ids.TenantID(tenant),
			Kind:          promotion.Banner,
			PlacementCode: code,
			Position:      1,
			Target:        target,
			Creative:      testCreative(tenant),
			Period:        promotion.Period{From: "2026-11-02", To: "2026-11-08"},
			Marking:       promotion.Marking{ERID: "erid"},
			Status:        promotion.Active,
			Version:       1,
		})
	}
	seed("1", "t1", promotion.HomeTopBanner, "")
	seed("2", "t1", promotion.HomeFeedBanner, "")
	seed("3", "t2", promotion.HomeFeedBanner, "")
	seed("4", "t2", promotion.CategoryBanner, "c1")
	seed("5", "hidden", promotion.CategoryBanner, "c2")
	board := app.NewBannerBoard(e.store, e.clock, fake.Random{}, time.UTC)
	show := func(category string) []app.SponsoredBanner {
		t.Helper()
		rows, err := board.Sponsored(ctx, category)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	home := show("")
	if len(home) != 2 || home[0].ShopSlug != "t1" || home[1].ShopSlug != "t2" {
		t.Fatalf("главная: %+v", home)
	}
	if home[0].ShopCategoryID != "c1" || home[0].ERID != "erid" || home[0].Creative != testCreative("t1") {
		t.Fatalf("содержимое баннера: %+v", home[0])
	}
	if rows := show("c1"); len(rows) != 1 || rows[0].PromotionID != "4" {
		t.Fatalf("категория: %+v", rows)
	}
	if rows := show("c2"); len(rows) != 0 {
		t.Fatalf("скрытый магазин: %+v", rows)
	}
	e.clock.Advance(7 * 24 * time.Hour)
	if rows := show(""); len(rows) != 0 {
		t.Fatalf("после конца недели: %+v", rows)
	}
}

func TestShopCategoriesSkipEmpty(t *testing.T) {
	e := bannersSetup(t)
	board := app.NewBannerBoard(e.store, e.clock, fake.Random{}, time.UTC)
	categories, err := board.ShopCategories(context.Background(), "t1")
	if err != nil || len(categories) != 2 || categories[0].ID != "c2" || categories[1].ID != "c1" {
		t.Fatalf("категории магазина: %+v, %v", categories, err)
	}
}
