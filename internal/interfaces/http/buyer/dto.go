package buyer

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	catalogview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/view"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

type alertsJSON struct {
	PriceDrops int `json:"priceDrops"`
}

type profileJSON struct {
	Name          string              `json:"name"`
	Region        *buyer.Region       `json:"region"`
	PickupPoint   *buyer.Pickup       `json:"pickupPoint"`
	Notifications buyer.Notifications `json:"notifications"`
	Alerts        alertsJSON          `json:"alerts"`
}

type favoriteJSON struct {
	catalogview.OfferJSON
	Listed bool `json:"listed"`
}

type watchJSON struct {
	Offer        catalogview.OfferJSON `json:"offer"`
	PriceAtWatch httpkit.Rubles        `json:"priceAtWatch"`
	CurrentPrice *httpkit.Rubles       `json:"currentPrice"`
	TargetPrice  *httpkit.Rubles       `json:"targetPrice,omitempty"`
	Dropped      bool                  `json:"dropped"`
}

type targetPriceJSON struct {
	TargetPrice *httpkit.Rubles `json:"targetPrice"`
}

type startLoginJSON struct {
	Phone string `json:"phone"`
	Exp   int64  `json:"exp,omitempty"`
}

type checkLoginJSON struct {
	ChallengeID string `json:"challengeId"`
}

type challengeJSON struct {
	ChallengeID     string    `json:"challengeId"`
	Status          string    `json:"status"`
	CallPhone       string    `json:"callPhone,omitempty"`
	CallPhonePretty string    `json:"callPhonePretty,omitempty"`
	ExpiresAt       time.Time `json:"expiresAt"`
}

type loginJSON struct {
	challengeJSON
	Buyer            *buyerJSON `json:"buyer,omitempty"`
	SessionExpiresAt *time.Time `json:"sessionExpiresAt,omitempty"`
}

type buyerJSON struct {
	Exp   int64  `json:"exp,omitempty"`
	ID    string `json:"id"`
	Phone string `json:"phone"`
}
