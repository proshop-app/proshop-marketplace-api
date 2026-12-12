package buyer

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

// PublicBuyer допускает устаревший вход на публичных страницах: недействительный access — гость, не 401.
func (h *Handlers) PublicBuyer(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if httpkit.SessionToken(r) == "" {
			next(w, r)
			return
		}
		session, err := h.auth.Authenticate(r.Context(), httpkit.SessionToken(r))
		if err != nil {
			if errs.CodeOf(err) != errs.Unauthorized {
				httpkit.WriteError(w, r, err)
				return
			}
			next(w, r)
			return
		}
		next(w, httpkit.WithBuyer(r, session.BuyerID))
	}
}
