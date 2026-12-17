package promotion

import (
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	catalogview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/view"
	participantview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/participant/view"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type sponsoredJSON struct {
	Position    int                   `json:"position"`
	PromotionID ids.UUID              `json:"promotionId"`
	ERID        string                `json:"erid"`
	Offer       catalogview.OfferJSON `json:"offer"`
}

type sponsoredStoreJSON struct {
	PromotionID ids.UUID                     `json:"promotionId"`
	ERID        string                       `json:"erid"`
	Shop        participantview.ShopCardJSON `json:"shop"`
}

type bannerShopJSON struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type sponsoredBannerJSON struct {
	Place          string             `json:"place"`
	PromotionID    ids.UUID           `json:"promotionId"`
	ERID           string             `json:"erid"`
	Shop           bannerShopJSON     `json:"shop"`
	ShopCategoryID string             `json:"shopCategoryId,omitempty"`
	Creative       promotion.Creative `json:"creative"`
}
