package promotion

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func (h *Handlers) placements(w http.ResponseWriter, r *http.Request) {
	tenant := promotionAccess(r).TenantID != ""
	view, err := h.service.PlacementViews(r.Context(), tenant)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := []any{}
	for _, state := range view.Items {
		items = append(items, placementMoneyResponse(r, state))
	}
	if tenant {
		httpkit.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "nextMonday": view.NextMonday})
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, items)
}

func (h *Handlers) configure(w http.ResponseWriter, r *http.Request) {
	var body promotionPlacementRublesJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	prices := map[int]money.Money{}
	for position, value := range body.PositionPrices {
		prices[position] = money.FromKopecks(int64(value))
	}
	state, err := h.service.ConfigurePlacement(
		r.Context(),
		r.PathValue("code"),
		body.SlotLimit,
		money.FromKopecks(int64(body.DefaultPriceRubles)),
		prices,
		body.Active,
		body.ExpectedVersion,
	)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, placementMoneyResponse(r, state))
}

func (h *Handlers) calendar(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	result, err := h.service.Calendar(r.Context(), r.PathValue("code"), q.Get("from"), q.Get("to"), q.Get("categoryId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}

func (h *Handlers) availability(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	position, err := httpkit.IntParam(q.Get("position"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	weeks, err := httpkit.IntParam(q.Get("weeks"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.service.Availability(
		r.Context(),
		q.Get("placementCode"),
		position,
		q.Get("from"),
		weeks,
		q.Get("categoryId"),
	)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}
