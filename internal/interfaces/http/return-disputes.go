package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

type resolveReturnJSON struct {
	Outcome string `json:"outcome"`
	Comment string `json:"comment"`
}

func (h returnHandlers) disputes(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page, err := h.service.Disputes(r.Context(), query.Get("cursor"), query.Get("limit"))
	returnResponseJSON(w, r, http.StatusOK, returnPageView(page), err)
}

func (h returnHandlers) dispute(w http.ResponseWriter, r *http.Request) {
	tenant, id, err := returnPathIDs(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	card, err := h.service.Dispute(r.Context(), tenant, id, principalFrom(r).ID)
	returnResponseJSON(w, r, http.StatusOK, card, err)
}

func (h returnHandlers) photos(w http.ResponseWriter, r *http.Request) {
	tenant, id, err := returnPathIDs(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	photos, err := h.service.Photos(r.Context(), tenant, id, principalFrom(r).ID)
	returnResponseJSON(w, r, http.StatusOK, photos, err)
}

func (h returnHandlers) resolve(w http.ResponseWriter, r *http.Request) {
	tenant, id, err := returnPathIDs(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var body resolveReturnJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	command := ports.ResolveReturn{
		OperatorID: principalFrom(r).ID,
		Outcome:    body.Outcome,
		Comment:    body.Comment,
	}
	card, err := h.service.Resolve(r.Context(), tenant, id, command)
	returnResponseJSON(w, r, http.StatusOK, card, err)
}
