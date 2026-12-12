package participant

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
)

// participantJSON — участник в операторском ответе.
type participantJSON struct {
	Card              operatorCardJSON             `json:"card"`
	CardReady         bool                         `json:"cardReady"`
	CardMissing       []string                     `json:"cardMissing"`
	AwaitingReview    bool                         `json:"awaitingReview"`
	DeliveryValid     bool                         `json:"deliveryValid"`
	LastDecision      *participationDecisionJSON   `json:"lastDecision"`
	ProbationOffers   int                          `json:"probationOffers"`
	Trust             string                       `json:"trust"`
	ApprovedOffers    int                          `json:"approvedOffers"`
	TenantID          string                       `json:"tenantId"`
	Slug              string                       `json:"slug"`
	Name              string                       `json:"name"`
	Stage             string                       `json:"stage"`
	Enabled           bool                         `json:"enabled"`
	Delivery          participant.DeliverySettings `json:"delivery"`
	SettingsSyncedAt  *time.Time                   `json:"settingsSyncedAt"`
	TenantStatus      string                       `json:"tenantStatus"`
	Visible           bool                         `json:"visible"`
	CheckoutAvailable bool                         `json:"checkoutAvailable"`
	Version           int64                        `json:"version"`
	CreatedAt         time.Time                    `json:"createdAt"`
	UpdatedAt         time.Time                    `json:"updatedAt"`
}

type participantListJSON struct {
	Items  []participantJSON `json:"items"`
	Total  int               `json:"total"`
	Limit  int               `json:"limit"`
	Offset int               `json:"offset"`
}

type createParticipantJSON struct {
	TenantID string `json:"tenantId"`
	Name     string `json:"name"`
}

type operatorCardJSON struct {
	Logo   *string                  `json:"logo"`
	Mark   *string                  `json:"mark"`
	Cover  *string                  `json:"cover"`
	Hidden []participant.CardHidden `json:"hidden"`
}

type participantDeliveryJSON struct {
	Version  int64                        `json:"version"`
	Delivery participant.DeliverySettings `json:"delivery"`
}
