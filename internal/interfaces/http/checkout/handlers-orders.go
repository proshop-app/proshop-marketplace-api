package checkout

import (
	"net/http"

	checkoutrequest "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout/request"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (h *Handlers) createOrders(w http.ResponseWriter, r *http.Request) {
	id, err := checkoutrequest.CheckoutID(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	var body createOrdersJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	result, err := h.checkouts.CreateOrdersView(r.Context(), httpkit.BuyerID(r.Context()), id, body.Contact)
	h.Respond(w, r, http.StatusOK, result, err)
}

// paymentReturn игнорирует параметры браузера: статус подтверждается сервером через оплату или опрос.
func (h *Handlers) paymentReturn(w http.ResponseWriter, r *http.Request) {
	id, err := checkoutrequest.CheckoutID(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	if _, err := h.checkouts.Get(r.Context(), httpkit.BuyerID(r.Context()), id); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]string{
		"status":     "checking_payment",
		"message":    "Проверяем оплату",
		"checkoutId": string(id),
	})
}

func (h *Handlers) cancel(w http.ResponseWriter, r *http.Request) {
	id, err := checkoutrequest.CheckoutID(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	result, err := h.checkouts.CancelView(r.Context(), httpkit.BuyerID(r.Context()), id)
	h.Respond(w, r, http.StatusOK, result, err)
}

func (h *Handlers) removeGroup(w http.ResponseWriter, r *http.Request) {
	id, err := checkoutrequest.CheckoutID(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	tenant := ids.TenantID(r.PathValue("tenantId"))
	result, err := h.checkouts.RemoveGroupView(r.Context(), httpkit.BuyerID(r.Context()), id, tenant)
	h.Respond(w, r, http.StatusOK, result, err)
}
