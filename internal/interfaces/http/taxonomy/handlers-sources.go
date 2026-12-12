package taxonomy

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func (h *Handlers) dictionarySources(w http.ResponseWriter, r *http.Request) {
	current, err := h.service.Current(r.Context())
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	version, body, err := h.sources.response(current)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	if taxonomyCached(w, r, version) {
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(body)
}
