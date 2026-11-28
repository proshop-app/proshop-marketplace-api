package participant

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// OperatorAction задаёт действие оператора над участником.
type OperatorAction int

// Действия оператора с участником.
const (
	DisableParticipant OperatorAction = iota
	EnableParticipant
	SetParticipantTrust
)

// ApplyDecision применяет выбранное действие и возвращает состояние участника.
func (s *Service) ApplyDecision(
	ctx context.Context,
	id ids.TenantID,
	action OperatorAction,
	trust string,
	decision participant.Decision,
) (View, error) {
	switch action {
	case SetParticipantTrust:
		return s.SetTrust(ctx, id, trust, decision)
	case EnableParticipant:
		return s.Enable(ctx, id, decision)
	default:
		return s.Disable(ctx, id, decision)
	}
}
