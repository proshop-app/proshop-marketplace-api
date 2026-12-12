package catalog

import (
	"net/http"

	catalogview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/view"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func (h *Handlers) variants(w http.ResponseWriter, r *http.Request) {
	block, err := h.queries.Variants(
		r.Context(),
		r.PathValue("tenantId"),
		r.PathValue("groupId"),
	)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", httpkit.PublicCatalogCacheControl)
	httpkit.WriteJSON(w, http.StatusOK, catalogview.VariantResponse(block))
}
