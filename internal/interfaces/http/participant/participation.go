package participant

import (
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
)

func toParticipationDecision(d *participant.LastDecision) *participationDecisionJSON {
	if d == nil {
		return nil
	}
	return &participationDecisionJSON{
		Reason:   moderation.DecisionReason(d.Reason, d.ReasonMessage),
		Note:     d.Note,
		At:       d.At,
		Operator: moderation.Actor{ID: d.Operator.ID, Name: d.Operator.Name},
	}
}
