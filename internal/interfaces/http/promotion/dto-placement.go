package promotion

import (
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
)

type promotionPlacementJSON struct {
	Code                string          `json:"code"`
	Surface             string          `json:"surface"`
	Title               string          `json:"title"`
	Positions           []int           `json:"positions"`
	SlotLimit           int             `json:"slotLimit"`
	PositionPrices      map[int]int64   `json:"positionPrices"`
	DefaultPriceKopecks int64           `json:"defaultPriceKopecks"`
	Active              bool            `json:"active"`
	Scope               promotion.Scope `json:"scope"`
	Version             int64           `json:"version"`
	// Banner — точные размеры картинок, если место продаёт баннер.
	Banner          *promotion.BannerTemplate `json:"banner,omitempty"`
	ExpectedVersion int64                     `json:"expectedVersion,omitempty"`
}
