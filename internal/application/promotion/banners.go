package promotion

import (
	"context"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// SponsoredBanner — баннер магазина на своём месте. Адрес собирает витрина: страница магазина
// и, если магазин выбрал, категория на ней.
type SponsoredBanner struct {
	Place          string
	PromotionID    ids.UUID
	ERID           string
	ShopSlug       string
	ShopName       string
	ShopCategoryID string
	Creative       promotion.Creative
}

// BannerBoard выбирает баннеры главной и страниц категорий.
type BannerBoard struct {
	uow      ports.UnitOfWork
	clock    ports.Clock
	random   promotion.Random
	location *time.Location
}

// NewBannerBoard получает календарь площадки и генератор ротации.
func NewBannerBoard(
	uow ports.UnitOfWork,
	clock ports.Clock,
	random promotion.Random,
	location *time.Location,
) *BannerBoard {
	return &BannerBoard{uow: uow, clock: clock, random: random, location: location}
}

// Sponsored возвращает баннеры категории, а без категории — баннеры главной. Непроданное место
// в ответ не попадает.
func (b *BannerBoard) Sponsored(ctx context.Context, category string) ([]SponsoredBanner, error) {
	places := promotion.HomeBanners()
	if category != "" {
		places = []string{promotion.CategoryBanner}
	}
	result := []SponsoredBanner{}
	err := b.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		day := b.clock.Now().In(b.location).Format(time.DateOnly)
		active, err := tx.Promotion().Select(ctx, promotion.Selection{
			Filter:     promotion.Filter{Status: promotion.Active, From: day, To: day},
			Places:     places,
			CategoryID: category,
		})
		if err != nil || len(active) == 0 {
			return err
		}
		shown, cards, err := shownStores(ctx, tx, active)
		if err != nil {
			return err
		}
		for _, campaign := range promotion.PickBanners(shown, places, b.random) {
			shop := cards[campaign.TenantID]
			result = append(result, SponsoredBanner{
				Place:          campaign.PlacementCode,
				PromotionID:    campaign.ID,
				ERID:           campaign.Marking.ERID,
				ShopSlug:       shop.Slug,
				ShopName:       shop.Name,
				ShopCategoryID: campaign.Target.ShopCategoryID,
				Creative:       campaign.Creative,
			})
		}
		return nil
	})
	return result, err
}

// ShopCategories возвращает категории, в которых у магазина есть товары на площадке: из них он
// выбирает, где показать баннер и что открыть по нему.
func (b *BannerBoard) ShopCategories(ctx context.Context, tenant ids.TenantID) ([]ports.StoreCategory, error) {
	var result []ports.StoreCategory
	err := b.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		var err error
		result, err = tx.StoreCards().Categories(ctx, tenant)
		return err
	})
	return result, err
}

// checkShopCategories не даёт баннеру вести в пустую категорию или показываться в чужой.
func checkShopCategories(ctx context.Context, tx ports.Tx, tenant ids.TenantID, target promotion.Target) error {
	if target.CategoryID == "" && target.ShopCategoryID == "" {
		return nil
	}
	categories, err := tx.StoreCards().Categories(ctx, tenant)
	if err != nil {
		return err
	}
	known := make(map[string]bool, len(categories)+1)
	known[""] = true
	for _, category := range categories {
		known[category.ID] = true
	}
	if !known[target.CategoryID] || !known[target.ShopCategoryID] {
		return promotion.ErrShopCategoryUnknown
	}
	return nil
}
