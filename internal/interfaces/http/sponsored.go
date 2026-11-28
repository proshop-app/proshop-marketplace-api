package http

import (
	"net/http"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type sponsoredJSON struct {
	Position    int       `json:"position"`
	PromotionID ids.UUID  `json:"promotionId"`
	ERID        string    `json:"erid"`
	Offer       offerJSON `json:"offer"`
}

func (h *promotionHandlers) sponsored(w http.ResponseWriter, r *http.Request) {
	query, err := parseOfferQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	rows, err := h.service.Sponsored(r.Context(), query)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := []sponsoredJSON{}
	for _, row := range rows {
		offer := toOfferJSON(appcatalog.OfferCard{Offer: row.Offer}, false)
		annotateDelivery(&offer, r)
		items = append(items, sponsoredJSON{
			Position:    row.Position,
			PromotionID: row.PromotionID,
			ERID:        row.ERID,
			Offer:       offer,
		})
	}
	w.Header().Set("Cache-Control", publicCatalogCacheControl)
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *promotionHandlers) events(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Events []promotion.Beacon `json:"events"`
	}
	if err := readJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	if err := h.service.RecordEvents(r.Context(), clientIP(r, h.trustedProxies), body.Events); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
