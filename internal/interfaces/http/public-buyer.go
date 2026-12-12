package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

// publicBuyer допускает устаревший вход на публичных страницах: недействительный access — гость, не 401.
func publicBuyer(auth *appbuyer.Auth, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if sessionToken(r) == "" {
			next(w, r)
			return
		}
		session, err := auth.Authenticate(r.Context(), sessionToken(r))
		if err != nil {
			if errs.CodeOf(err) != errs.Unauthorized {
				writeError(w, r, err)
				return
			}
			next(w, r)
			return
		}
		next(w, httpkit.WithBuyer(r, session.BuyerID))
	}
}
