package promotion

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// ServerAPI проверяет служебный токен API магазинов.
func ServerAPI(token string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if token == "" {
			http.NotFound(w, r)
			return
		}
		supplied, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(token), []byte(supplied)) != 1 {
			httpkit.WriteError(w, r, promotion.ErrUnauthorized)
			return
		}
		next(w, r)
	}
}
