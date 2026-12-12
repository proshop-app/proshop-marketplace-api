package operator

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/domain/operator"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func (h *Handlers) profileAllowed(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if h.origin == "" || (origin != "" && origin != h.origin) ||
		r.Header.Get("X-Requested-With") != "KvazarOperator" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		httpkit.WriteError(w, r, operator.ErrForbidden)

		return false
	}

	return true
}
