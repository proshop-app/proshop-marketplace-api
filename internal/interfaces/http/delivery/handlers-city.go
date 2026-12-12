package delivery

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func (h *Handlers) detect(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	result, err := h.service.Detect(r.Context(), httpkit.ClientIP(r, h.trustedProxies))
	if err != nil {
		writeCityError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}

func (h *Handlers) suggest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	values := r.URL.Query()
	if len(values["value"]) != 1 {
		httpkit.WriteError(w, r, httpkit.ErrInvalidQuery)
		return
	}
	items, err := h.service.Suggest(r.Context(), httpkit.ClientIP(r, h.trustedProxies), values.Get("value"))
	if err != nil {
		writeCityError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, cityPageJSON{Items: items})
}
