package reference

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func (h *Handlers) discovery(w http.ResponseWriter, r *http.Request) {
	dictionaries, err := h.service.Dictionaries(r.Context())
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, http.StatusOK, discoveryJSON{SchemaVersion: 1, Dictionaries: dictionaries})
}
