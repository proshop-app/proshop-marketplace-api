package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

type promotionPlacementJSON struct {
	Code                string          `json:"code"`
	Surface             string          `json:"surface"`
	Title               string          `json:"title"`
	Positions           []int           `json:"positions"`
	SlotLimit           int             `json:"slotLimit"`
	PositionPrices      map[int]int64   `json:"positionPrices"`
	DefaultPriceKopecks int64           `json:"defaultPriceKopecks"`
	Active              bool            `json:"active"`
	Scope               promotion.Scope `json:"scope"`
	Version             int64           `json:"version"`
	ExpectedVersion     int64           `json:"expectedVersion,omitempty"`
}

func placementResponse(p promotion.PlacementState) promotionPlacementJSON {
	prices := map[int]int64{}
	for position, value := range p.PositionPrices {
		prices[position] = value.Kopecks()
	}
	return promotionPlacementJSON{
		Code:                p.Code,
		Surface:             p.Surface,
		Title:               p.Title,
		Positions:           p.Positions,
		SlotLimit:           p.SlotLimit,
		PositionPrices:      prices,
		DefaultPriceKopecks: p.DefaultPrice.Kopecks(),
		Active:              p.Active,
		Scope:               p.Scope,
		Version:             p.Version,
	}
}

func (h *promotionHandlers) placements(w http.ResponseWriter, r *http.Request) {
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

func (h *promotionHandlers) configure(w http.ResponseWriter, r *http.Request) {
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

func (h *promotionHandlers) calendar(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	result, err := h.service.Calendar(r.Context(), r.PathValue("code"), q.Get("from"), q.Get("to"), q.Get("categoryId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}

func (h *promotionHandlers) availability(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	position, err := intParam(q.Get("position"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	weeks, err := intParam(q.Get("weeks"))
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
