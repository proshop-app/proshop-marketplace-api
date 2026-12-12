package moneyrefund

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (h Handlers) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, err := h.service.List(r.Context(), q.Get("state"), q.Get("tenantId"), q.Get("after"), q.Get("limit"))
	httpkit.Respond(w, r, http.StatusOK, page, err)
}

func (h Handlers) detail(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseUUID(r.PathValue("id"))
	if err != nil {
		httpkit.WriteError(w, r, moneyrefund.ErrNotFound)
		return
	}
	q := r.URL.Query()
	detail, err := h.service.Detail(r.Context(), id, q.Get("attemptsBefore"), q.Get("attemptsLimit"))
	httpkit.Respond(w, r, http.StatusOK, detail, err)
}

func (h Handlers) retry(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseUUID(r.PathValue("id"))
	if err != nil {
		httpkit.WriteError(w, r, moneyrefund.ErrNotFound)
		return
	}
	var body moneyRefundRetryJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	commandID, err := ids.ParseUUID(string(body.CommandID))
	if err != nil || body.ExpectedVersion < 1 {
		httpkit.WriteError(w, r, moneyrefund.ErrQuery)
		return
	}
	command := ports.RefundCommand{
		ID:              commandID,
		RefundID:        id,
		ExpectedVersion: body.ExpectedVersion,
		Actor:           httpkit.Principal(r).ID,
	}
	result, err := h.service.Retry(r.Context(), command)
	httpkit.Respond(w, r, http.StatusAccepted, result, err)
}
