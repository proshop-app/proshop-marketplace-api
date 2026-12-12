package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

const itemImagesRequestBytes = 8 << 20

var errItemContentCopyUnavailable = errs.New(
	errs.Unavailable,
	"catalog.item_content_copy",
	"проверка разрешения недоступна",
)

type itemImagesRequest struct {
	Rows   []catalogitem.VariantCopyRequest `json:"rows,omitempty"`
	Images []string                         `json:"images"`
}

type itemImagesAuthorization struct {
	Allowed bool `json:"allowed"`
}

func itemContentCopyHandler(service *catalogitem.ContentCopy) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			writeError(w, r, errItemContentCopyUnavailable)
			return
		}
		var request itemImagesRequest
		if err := httpkit.DecodeLimited(w, r, &request, itemImagesRequestBytes); err != nil {
			writeError(w, r, err)
			return
		}
		if request.Rows != nil {
			if request.Images != nil {
				writeError(w, r, catalog.ErrItemInvalid)
				return
			}
			result, err := service.AllowsVariants(
				r.Context(),
				r.PathValue("tenantId"),
				r.PathValue("itemId"),
				request.Rows,
			)
			if err != nil {
				writeError(w, r, err)
				return
			}
			httpkit.WriteJSON(w, http.StatusOK, result)
			return
		}
		allowed, err := service.AllowsImages(r.Context(), r.PathValue("itemId"), request.Images)
		if err != nil {
			writeError(w, r, err)
			return
		}
		httpkit.WriteJSON(w, http.StatusOK, itemImagesAuthorization{Allowed: allowed})
	}
}
