package reference

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const brandCandidateBodyLimit = 1 << 20

func (h *Handlers) submitBrandCandidates(w http.ResponseWriter, r *http.Request) {
	if h.intake == nil {
		httpkit.WriteError(w, r, httpkit.ErrRouteNotFound)
		return
	}
	tenant, err := ids.ParseTenantID(r.PathValue("tenantId"))
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	httpkit.RememberTenant(r.Context(), tenant)
	var request brandCandidateRequest
	if err := httpkit.DecodeLimited(w, r, &request, brandCandidateBodyLimit); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	items, err := h.intake.SubmitBrands(r.Context(), tenant, request.Items)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, brandCandidateResponse{Items: items})
}
