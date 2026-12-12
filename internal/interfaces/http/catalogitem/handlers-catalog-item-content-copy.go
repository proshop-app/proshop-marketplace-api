package catalogitem

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

const itemImagesRequestBytes = 8 << 20

var errItemContentCopyUnavailable = errs.New(
	errs.Unavailable,
	"catalog.item_content_copy",
	"проверка разрешения недоступна",
)

func (h *Handlers) authorizeImages(w http.ResponseWriter, r *http.Request) {
	if h.contentCopy == nil {
		httpkit.WriteError(w, r, errItemContentCopyUnavailable)
		return
	}
	var request itemImagesRequest
	if err := httpkit.DecodeLimited(w, r, &request, itemImagesRequestBytes); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	if request.Rows != nil {
		h.authorizeVariants(w, r, request)
		return
	}
	allowed, err := h.contentCopy.AllowsImages(r.Context(), r.PathValue("itemId"), request.Images)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, itemImagesAuthorization{Allowed: allowed})
}

func (h *Handlers) authorizeVariants(w http.ResponseWriter, r *http.Request, request itemImagesRequest) {
	if request.Images != nil {
		httpkit.WriteError(w, r, catalog.ErrItemInvalid)
		return
	}
	result, err := h.contentCopy.AllowsVariants(
		r.Context(),
		r.PathValue("tenantId"),
		r.PathValue("itemId"),
		request.Rows,
	)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}
