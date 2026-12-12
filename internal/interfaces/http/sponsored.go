package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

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
		offer := toOfferJSON(row.Offer, h.presentation)
		annotateDelivery(&offer, r)
		items = append(items, sponsoredJSON{
			Position:    row.Position,
			PromotionID: row.PromotionID,
			ERID:        row.ERID,
			Offer:       offer,
		})
	}
	w.Header().Set("Cache-Control", httpkit.PublicCatalogCacheControl)
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *promotionHandlers) events(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Events []promotion.Beacon `json:"events"`
	}
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	if err := h.service.RecordEvents(r.Context(), httpkit.ClientIP(r, h.trustedProxies), body.Events); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
