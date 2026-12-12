package returns

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func (h Handlers) disputes(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page, err := h.service.Disputes(r.Context(), query.Get("cursor"), query.Get("limit"))
	httpkit.Respond(w, r, http.StatusOK, returnPageView(page), err)
}

func (h Handlers) dispute(w http.ResponseWriter, r *http.Request) {
	tenant, id, err := returnPathIDs(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	card, err := h.service.Dispute(r.Context(), tenant, id, httpkit.Principal(r).ID)
	httpkit.Respond(w, r, http.StatusOK, card, err)
}

func (h Handlers) photos(w http.ResponseWriter, r *http.Request) {
	tenant, id, err := returnPathIDs(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	photos, err := h.service.Photos(r.Context(), tenant, id, httpkit.Principal(r).ID)
	httpkit.Respond(w, r, http.StatusOK, photos, err)
}

func (h Handlers) resolve(w http.ResponseWriter, r *http.Request) {
	tenant, id, err := returnPathIDs(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	var body resolveReturnJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	command := ports.ResolveReturn{
		OperatorID: httpkit.Principal(r).ID,
		Outcome:    body.Outcome,
		Comment:    body.Comment,
	}
	card, err := h.service.Resolve(r.Context(), tenant, id, command)
	httpkit.Respond(w, r, http.StatusOK, card, err)
}
