package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (h *promotionHandlers) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, err := intParam(q.Get("limit"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	offset, err := intParam(q.Get("offset"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	filter := promotion.Filter{
		ProductID: ids.ProductID(q.Get("productId")),
		Status:    promotion.Status(q.Get("status")),
		Kind:      promotion.Kind(q.Get("kind")),
		TenantID:  ids.TenantID(q.Get("tenantId")),
		From:      q.Get("from"),
		To:        q.Get("to"),
		Limit:     limit,
		Offset:    offset,
	}
	page, total, err := h.service.ListCampaigns(r.Context(), promotionAccess(r), filter)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := []any{}
	for _, state := range page.Items {
		body := campaignMoneyResponse(r, state)
		items = append(items, body)
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"items":  items,
		"total":  total,
		"limit":  page.Limit,
		"offset": page.Offset,
		"counts": page.Counts,
	})
}

func (h *promotionHandlers) decisions(w http.ResponseWriter, r *http.Request) {
	id, err := promotionID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.service.Decisions(r.Context(), promotionAccess(r), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}

func (h *promotionHandlers) stats(w http.ResponseWriter, r *http.Request) {
	id, err := promotionID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	q := r.URL.Query()
	result, err := h.service.Stats(r.Context(), promotionAccess(r), id, q.Get("from"), q.Get("to"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}

func (h *promotionHandlers) overview(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	result, err := h.service.Overview(r.Context(), q.Get("from"), q.Get("to"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, overviewMoneyResponse(result))
}
