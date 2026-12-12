package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

type variantGroupJSON struct {
	GroupID string `json:"groupId"`
}

func (h *catalogHandlers) variants(w http.ResponseWriter, r *http.Request) {
	block, err := h.queries.Variants(
		r.Context(),
		r.PathValue("tenantId"),
		r.PathValue("groupId"),
	)
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", httpkit.PublicCatalogCacheControl)
	httpkit.WriteJSON(w, http.StatusOK, variantResponse(block))
}
