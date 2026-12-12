package participant

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (h *Handlers) participation(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseTenantID(r.PathValue("tenantId"))
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	view, err := h.service.ParticipationView(r.Context(), id, r.Method == http.MethodPost)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	p := view.Participant
	httpkit.WriteJSON(w, http.StatusOK, participationJSON{
		Stage:          p.Stage,
		AwaitingReview: p.AwaitingReview,
		DeliveryValid:  view.DeliveryValid,
		LastDecision:   toParticipationDecision(p.LastDecision),
	})
}

func (h *Handlers) returnParticipant(w http.ResponseWriter, r *http.Request) {
	var body returnParticipantJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	id, err := ids.ParseTenantID(r.PathValue("tenantId"))
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	decision := participant.Decision{Operator: httpkit.Principal(r), Note: body.Note}
	if body.Reason != nil {
		if body.Reason.Code == "" {
			httpkit.WriteError(w, r, httpkit.ErrInvalidBody)
			return
		}
		decision.Reason = body.Reason.Code
	}
	view, err := h.service.Return(r.Context(), id, decision)
	respond(w, r, http.StatusOK, view, err)
}
