package promotion

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	apppromotion "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type bannerStub struct{ category string }

func (s *bannerStub) Sponsored(_ context.Context, category string) ([]apppromotion.SponsoredBanner, error) {
	s.category = category
	return []apppromotion.SponsoredBanner{{
		Place:    promotion.CategoryBanner,
		ERID:     "erid",
		ShopSlug: "t1",
		ShopName: "Магазин",
		Creative: promotion.Creative{Desktop: "d", Phone: "p"},
	}}, nil
}

func (*bannerStub) ShopCategories(context.Context, ids.TenantID) ([]ports.StoreCategory, error) {
	return nil, nil
}

func TestSponsoredBannersResponse(t *testing.T) {
	stub := &bannerStub{}
	handlers := New(Dependencies{Banners: stub})
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, sponsoredBannersPath+"?category=c1", nil)
	handlers.SponsoredBanners(response, request)
	if response.Code != http.StatusOK || stub.category != "c1" {
		t.Fatalf("ответ %d, категория %q", response.Code, stub.category)
	}
	var body struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	shop, _ := body.Items[0]["shop"].(map[string]any)
	creative, _ := body.Items[0]["creative"].(map[string]any)
	if shop["slug"] != "t1" || creative["phone"] != "p" || body.Items[0]["erid"] != "erid" {
		t.Fatalf("баннер: %s", response.Body)
	}
	if _, exists := body.Items[0]["shopCategoryId"]; exists {
		t.Fatal("пустая категория страницы не передаётся")
	}
}

func TestPlacementTellsBannerSize(t *testing.T) {
	banner := placementResponse(promotion.PlacementState{Code: promotion.HomeTopBanner})
	want := promotion.BannerTemplate{
		Desktop: promotion.BannerSize{Width: 2880, Height: 576},
		Phone:   promotion.BannerSize{Width: 1170, Height: 450},
	}
	if banner.Banner == nil || *banner.Banner != want {
		t.Fatalf("размеры баннера: %+v", banner.Banner)
	}
	if store := placementResponse(promotion.PlacementState{Code: promotion.HomeStores}); store.Banner != nil {
		t.Fatalf("размеры у места без баннера: %+v", store.Banner)
	}
}
