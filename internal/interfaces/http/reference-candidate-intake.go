package httpapi

import (
	"net/http"

	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const brandCandidateBodyLimit = 1 << 20

type brandCandidateRequest struct {
	Items []appreference.CandidateRequest `json:"items"`
}

type brandCandidateResponse struct {
	Items []appreference.CandidateResult `json:"items"`
}

func submitBrandCandidates(service *appreference.CandidateIntake) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			writeError(w, r, ErrRouteNotFound)
			return
		}
		tenant, err := ids.ParseTenantID(r.PathValue("tenantId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		rememberTenant(r.Context(), tenant)
		var request brandCandidateRequest
		if err := decodeLimited(w, r, &request, brandCandidateBodyLimit); err != nil {
			writeError(w, r, err)
			return
		}
		items, err := service.SubmitBrands(r.Context(), tenant, request.Items)
		if err != nil {
			writeError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, brandCandidateResponse{Items: items})
	}
}
