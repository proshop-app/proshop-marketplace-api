package moderationstatus

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (h *Handlers) get(w http.ResponseWriter, r *http.Request) {
	tenant, err := ids.ParseTenantID(r.PathValue("tenantId"))
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	products, err := statusProductIDs(r.URL.Query())
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	result, err := h.service.Get(r.Context(), tenant, products)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}
