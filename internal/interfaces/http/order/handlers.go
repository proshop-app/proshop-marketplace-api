package order

import (
	"net/http"

	checkoutview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout/view"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// Orders возвращает список покупок текущего покупателя.
func (h *Handlers) Orders(w http.ResponseWriter, r *http.Request) {
	after, err := orderCursor(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	page, err := h.checkouts.PurchaseViews(r.Context(), httpkit.BuyerID(r.Context()), after, EncodeCheckout)
	WriteOrderList(w, r, page, err)
}

// pickupHistory — пункты выдачи прошлых заказов для подсказки на оформлении, без снимков покупок.
func (h *Handlers) pickupHistory(w http.ResponseWriter, r *http.Request) {
	points, err := h.checkouts.PickupHistory(r.Context(), httpkit.BuyerID(r.Context()))
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	items := make([]checkoutview.SelectionJSON, 0, len(points))
	for _, point := range points {
		items = append(items, checkoutview.Selection(point))
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// OperatorList возвращает операторский список покупок.
func (h *Handlers) OperatorList(w http.ResponseWriter, r *http.Request) {
	filter := r.URL.Query().Get("stuck")
	if filter != "" && filter != "true" && filter != "false" {
		httpkit.WriteError(w, r, httpkit.ErrInvalidQuery)
		return
	}
	after, err := operatorOrderCursor(r, filter == "true")
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	page, err := h.checkouts.OperatorViews(r.Context(), after, filter == "true", EncodeCheckout)
	WriteOrderList(w, r, page, err)
}
