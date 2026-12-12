package operator

import (
	"net/http"
	"strconv"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func (h *Handlers) snapshot(w http.ResponseWriter, r *http.Request) {
	snapshot, err := h.updates.Snapshot(r.Context())
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, http.StatusOK, snapshot)
}

func (h *Handlers) arrivals(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	after, afterErr := strconv.ParseInt(query.Get("after"), 10, 64)
	through, throughErr := strconv.ParseInt(query.Get("through"), 10, 64)
	if afterErr != nil || throughErr != nil {
		httpkit.WriteError(w, r, httpkit.ErrInvalidQuery)
		return
	}

	count, err := h.updates.Arrivals(r.Context(), ports.OperatorList(query.Get("section")), after, through)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, http.StatusOK, operatorArrivalsResponse{Added: count})
}
