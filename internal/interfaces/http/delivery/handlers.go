package delivery

import (
	"net/http"

	checkoutrequest "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout/request"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// carriers — подключённые перевозчики для переключателя карты.
func (h *Handlers) carriers(w http.ResponseWriter, _ *http.Request) {
	carriers := h.directory.Carriers()
	body := make([]carrierJSON, 0, len(carriers))

	for _, carrier := range carriers {
		body = append(body, carrierJSON{Code: string(carrier.Code), Name: carrier.Name})
	}

	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"items": body})
}

// pickupPoints — пункты перевозчика: ?carrier=&city=
func (h *Handlers) pickupPoints(w http.ResponseWriter, r *http.Request) {
	query, err := pickupQuery(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	result, err := h.directory.Query(r.Context(), query)
	writePickupArea(w, r, query, result, err)
}

// CheckoutPickupPoints не читает реестр всех магазинов и ограничивает размер ответа карте.
func (h *Handlers) CheckoutPickupPoints(w http.ResponseWriter, r *http.Request) {
	id, err := checkoutrequest.CheckoutID(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	query, err := pickupQuery(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	result, err := h.directory.CheckoutPoints(
		r.Context(),
		h.checkouts,
		httpkit.BuyerID(r.Context()),
		id,
		query,
	)
	writePickupArea(w, r, query, result, err)
}
