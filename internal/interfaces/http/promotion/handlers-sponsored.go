package promotion

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	catalogquery "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/query"
	catalogview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/view"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	participantview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/participant/view"
)

// Sponsored возвращает рекламные предложения.
func (h *Handlers) Sponsored(w http.ResponseWriter, r *http.Request) {
	query, err := catalogquery.ParseOfferQuery(r)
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
		offer := catalogview.Offer(row.Offer, h.presentation)
		catalogview.AnnotateDelivery(&offer, r)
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

// SponsoredStores возвращает рекламный ряд магазинов главной.
func (h *Handlers) SponsoredStores(w http.ResponseWriter, r *http.Request) {
	rows, err := h.stores.Sponsored(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := make([]sponsoredStoreJSON, 0, len(rows))
	for _, row := range rows {
		items = append(items, sponsoredStoreJSON{
			PromotionID: row.PromotionID,
			ERID:        row.ERID,
			Shop:        participantview.ShopCard(row.Shop),
		})
	}
	w.Header().Set("Cache-Control", httpkit.PublicCatalogCacheControl)
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// SponsoredBanners возвращает баннеры категории, а без категории — баннеры главной.
func (h *Handlers) SponsoredBanners(w http.ResponseWriter, r *http.Request) {
	rows, err := h.banners.Sponsored(r.Context(), r.URL.Query().Get("category"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := make([]sponsoredBannerJSON, 0, len(rows))
	for _, row := range rows {
		items = append(items, sponsoredBannerResponse(row))
	}
	w.Header().Set("Cache-Control", httpkit.PublicCatalogCacheControl)
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handlers) shopCategories(w http.ResponseWriter, r *http.Request) {
	items, err := h.banners.ShopCategories(r.Context(), promotionAccess(r).TenantID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handlers) events(w http.ResponseWriter, r *http.Request) {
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
