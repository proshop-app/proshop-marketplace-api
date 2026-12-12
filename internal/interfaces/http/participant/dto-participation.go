package participant

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
)

type participationDecisionJSON struct {
	Reason   *moderation.ReasonCode `json:"reason"`
	Note     string                 `json:"note"`
	At       time.Time              `json:"at"`
	Operator moderation.Actor       `json:"operator"`
}

type participationJSON struct {
	Stage          participant.Stage          `json:"stage"`
	AwaitingReview bool                       `json:"awaitingReview"`
	DeliveryValid  bool                       `json:"deliveryValid"`
	LastDecision   *participationDecisionJSON `json:"lastDecision"`
}

type returnParticipantJSON struct {
	Reason *moderation.ReasonCode `json:"reason"`
	Note   string                 `json:"note"`
}
