package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

const itemImagesRequestBytes = 28 << 10

var errItemContentCopyUnavailable = errs.New(
	errs.Unavailable,
	"catalog.item_content_copy",
	"проверка разрешения недоступна",
)

type itemImagesRequest struct {
	Images []string `json:"images"`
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
		if err := decodeLimited(w, r, &request, itemImagesRequestBytes); err != nil {
			writeError(w, r, err)
			return
		}
		allowed, err := service.AllowsImages(r.Context(), r.PathValue("itemId"), request.Images)
		if err != nil {
			writeError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, itemImagesAuthorization{Allowed: allowed})
	}
}
