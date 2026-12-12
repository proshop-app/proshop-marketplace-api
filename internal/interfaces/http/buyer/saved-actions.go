package buyer

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

const (
	// RefreshCookie называет защищённую cookie обновления входа покупателя.
	RefreshCookie      = "__Host-mp_key"
	staleSessionCookie = "__Host-mp_session"
)

func (h *Handlers) putSavedFavorite(w http.ResponseWriter, r *http.Request) {
	h.putSaved(ports.Favorites)(w, r)
}
func (h *Handlers) deleteSavedFavorite(w http.ResponseWriter, r *http.Request) {
	h.deleteSaved(ports.Favorites)(w, r)
}
func (h *Handlers) putSavedWatch(w http.ResponseWriter, r *http.Request) {
	h.putSaved(ports.PriceWatches)(w, r)
}
func (h *Handlers) deleteSavedWatch(w http.ResponseWriter, r *http.Request) {
	h.deleteSaved(ports.PriceWatches)(w, r)
}
