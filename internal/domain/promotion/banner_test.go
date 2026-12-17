package promotion_test

import (
	"errors"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const bannerUUID = "0b0a3c1e-4d55-4b6a-9b0e-1f2a3b4c5d6e"

// firstRandom всегда выбирает первого.
type firstRandom struct{}

func bannerCreative() promotion.Creative {
	return promotion.Creative{
		Desktop: "t1/marketplace/banner-2880x576-" + bannerUUID + "|1765965600000.webp",
		Phone:   "t1/marketplace/banner-1170x450-" + bannerUUID + "|1765965600000.webp",
	}
}

func TestBannerAcceptsOnlyExactSizes(t *testing.T) {
	valid := bannerCreative()
	for _, code := range []string{promotion.HomeTopBanner, promotion.HomeFeedBanner, promotion.CategoryBanner} {
		if err := valid.Validate(code); err != nil {
			t.Errorf("%s: %v", code, err)
		}
	}
	for name, creative := range map[string]promotion.Creative{
		"без картинок":     {},
		"без телефона":     {Desktop: valid.Desktop},
		"картинки местами": {Desktop: valid.Phone, Phone: valid.Desktop},
		"другой размер": {
			Desktop: "t1/marketplace/banner-2880x600-" + bannerUUID + "|1765965600000.webp",
			Phone:   valid.Phone,
		},
		"чужая папка": {
			Desktop: "t1/products/banner-2880x576-" + bannerUUID + "|1765965600000.webp",
			Phone:   valid.Phone,
		},
		"адрес вместо ключа": {Desktop: "https://example.com/" + valid.Desktop, Phone: valid.Phone},
	} {
		if err := creative.Validate(promotion.HomeTopBanner); !errors.Is(err, promotion.ErrCreativeSize) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := valid.Validate(promotion.HomeStores); !errors.Is(err, promotion.ErrInvalid) {
		t.Errorf("картинка на месте без баннера: %v", err)
	}
}

func bannerCampaign(id, tenant, place string) promotion.CampaignState {
	return promotion.CampaignState{
		ID:            ids.UUID(id),
		TenantID:      ids.TenantID(tenant),
		PlacementCode: place,
		Status:        promotion.Active,
	}
}

func (firstRandom) IntN(int) int { return 0 }

func pickHome(candidates ...promotion.CampaignState) []promotion.CampaignState {
	return promotion.PickBanners(candidates, promotion.HomeBanners(), firstRandom{})
}

func TestPickBannersPrefersDifferentShops(t *testing.T) {
	top := bannerCampaign("a", "t1", promotion.HomeTopBanner)
	feed := bannerCampaign("b", "t1", promotion.HomeFeedBanner)
	other := bannerCampaign("c", "t2", promotion.HomeFeedBanner)
	if picked := pickHome(top, feed, other); len(picked) != 2 || picked[0].ID != "a" || picked[1].ID != "c" {
		t.Fatalf("разные магазины: %+v", picked)
	}
	if picked := pickHome(top, feed); len(picked) != 2 || picked[1].ID != "b" {
		t.Fatalf("единственный покупатель обоих мест: %+v", picked)
	}
	if picked := pickHome(feed); len(picked) != 1 || picked[0].PlacementCode != promotion.HomeFeedBanner {
		t.Fatalf("непроданное место: %+v", picked)
	}
}
