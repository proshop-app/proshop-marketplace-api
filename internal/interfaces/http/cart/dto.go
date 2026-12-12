package cart

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

type cartLineJSON struct {
	Seller          *participant.Seller `json:"seller"`
	OfferID         string              `json:"offerId"`
	URL             string              `json:"url"`
	TenantID        string              `json:"tenantId"`
	ProductID       string              `json:"productId"`
	Name            string              `json:"name"`
	Quantity        int                 `json:"quantity"`
	Price           httpkit.Rubles      `json:"price"`
	Amount          httpkit.Rubles      `json:"amount"`
	BaseAmount      httpkit.Rubles      `json:"baseAmount"`
	Discount        httpkit.Rubles      `json:"discount"`
	DiscountPercent int                 `json:"discountPercent"`
	Issue           *string             `json:"issue"`
	AddedAt         time.Time           `json:"addedAt"`
}

// cartJSON — последний сохранённый снимок корзины; суммы — рубли.
type cartJSON struct {
	Groups    []cartGroupJSON `json:"groups"`
	ID        string          `json:"id"`
	Lines     []cartLineJSON  `json:"lines"`
	Total     httpkit.Rubles  `json:"total"`
	BaseTotal httpkit.Rubles  `json:"baseTotal"`
	Discount  httpkit.Rubles  `json:"discount"`
	Version   int64           `json:"version"`
	ExpiresAt time.Time       `json:"expiresAt"`
}

type cartPromoJSON struct {
	Code     string         `json:"code"`
	Valid    bool           `json:"valid"`
	Discount httpkit.Rubles `json:"discount"`
	Message  *string        `json:"message"`
}

type cartGroupJSON struct {
	TenantID  string         `json:"tenantId"`
	Total     httpkit.Rubles `json:"total"`
	BaseTotal httpkit.Rubles `json:"baseTotal"`
	Discount  httpkit.Rubles `json:"discount"`
	PromoCode *cartPromoJSON `json:"promoCode"`
}

type addKeyJSON struct {
	Key string `json:"key"`
}

type addLineJSON struct {
	OfferID  string `json:"offerId"`
	Quantity int    `json:"quantity"`
}

type quantityJSON struct {
	Quantity int `json:"quantity"`
}

type promoCodeJSON struct {
	Code string `json:"code"`
}
