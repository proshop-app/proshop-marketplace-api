package http

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type createOrdersJSON struct {
	Contact checkout.Contact `json:"contact"`
}

type checkoutListJSON struct {
	Items  []json.RawMessage       `json:"items"`
	Next   string                  `json:"next"`
	Issues []appcheckout.ReadIssue `json:"issues,omitempty"`
}

func (h *checkoutHandlers) createOrders(w http.ResponseWriter, r *http.Request) {
	id, err := checkoutPathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var body createOrdersJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.checkouts.CreateOrdersView(r.Context(), BuyerID(r.Context()), id, body.Contact)
	h.respond(w, r, http.StatusOK, result, err)
}

// paymentReturn игнорирует параметры браузера: статус подтверждается сервером через оплату или опрос.
func (h *checkoutHandlers) paymentReturn(w http.ResponseWriter, r *http.Request) {
	id, err := checkoutPathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if _, err := h.checkouts.Get(r.Context(), BuyerID(r.Context()), id); err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]string{
		"status":     "checking_payment",
		"message":    "Проверяем оплату",
		"checkoutId": string(id),
	})
}

func (h *checkoutHandlers) orders(w http.ResponseWriter, r *http.Request) {
	after, err := orderCursor(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.checkouts.PurchaseViews(r.Context(), BuyerID(r.Context()), after, encodeCheckout)
	writeOrderList(w, r, page, err)
}

// pickupHistory — пункты выдачи прошлых заказов для подсказки на оформлении, без снимков покупок.
func (h *checkoutHandlers) pickupHistory(w http.ResponseWriter, r *http.Request) {
	points, err := h.checkouts.PickupHistory(r.Context(), BuyerID(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := make([]selectionJSON, 0, len(points))
	for _, point := range points {
		items = append(items, toSelectionJSON(point))
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *checkoutHandlers) operatorList(w http.ResponseWriter, r *http.Request) {
	filter := r.URL.Query().Get("stuck")
	if filter != "" && filter != "true" && filter != "false" {
		writeError(w, r, httpkit.ErrInvalidQuery)
		return
	}
	after, err := operatorOrderCursor(r, filter == "true")
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.checkouts.OperatorViews(r.Context(), after, filter == "true", encodeCheckout)
	writeOrderList(w, r, page, err)
}

func orderCursor(r *http.Request) (ids.UUID, error) {
	raw := r.URL.Query().Get("after")
	if raw == "" {
		return "", nil
	}
	id, err := ids.ParseUUID(raw)
	if err != nil {
		return "", httpkit.ErrInvalidQuery
	}
	return id, nil
}

func operatorOrderCursor(r *http.Request, stuck bool) (checkout.ListCursor, error) {
	raw := r.URL.Query().Get("after")
	if !stuck || raw == "" {
		id, err := orderCursor(r)
		return checkout.ListCursor{ID: id}, err
	}

	date, rawID, found := strings.Cut(raw, "/")
	at, timeErr := time.Parse(time.RFC3339Nano, date)
	id, idErr := ids.ParseUUID(rawID)
	if !found || timeErr != nil || idErr != nil || !checkout.ValidStuckCursor(&at) {
		return checkout.ListCursor{}, httpkit.ErrInvalidQuery
	}
	return checkout.ListCursor{ID: id, StuckAt: &at}, nil
}

func writeOrderList(w http.ResponseWriter, r *http.Request, page appcheckout.OrderListView, err error) {
	if err != nil {
		writeError(w, r, err)
		return
	}
	logSellerReadFailures(r.Context(), page.SellerFailures, &page.ReadDiagnostics)
	items := make([]json.RawMessage, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, item)
	}
	httpkit.WriteJSON(w, http.StatusOK, checkoutListJSON{
		Items:  items,
		Next:   listCursorText(page.Next),
		Issues: page.Issues,
	})
}

func encodeCheckout(view appcheckout.View) ([]byte, error) {
	return json.Marshal(checkoutResponse(view))
}

// listCursorText — ключ продолжения: у «зависших» он несёт и время попадания в список.
func listCursorText(cursor checkout.ListCursor) string {
	if cursor.StuckAt == nil {
		return string(cursor.ID)
	}
	return cursor.StuckAt.UTC().Format(time.RFC3339Nano) + "/" + string(cursor.ID)
}

func (h *checkoutHandlers) cancel(w http.ResponseWriter, r *http.Request) {
	id, err := checkoutPathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.checkouts.CancelView(r.Context(), BuyerID(r.Context()), id)
	h.respond(w, r, http.StatusOK, result, err)
}

func (h *checkoutHandlers) removeGroup(w http.ResponseWriter, r *http.Request) {
	id, err := checkoutPathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	tenant := ids.TenantID(r.PathValue("tenantId"))
	result, err := h.checkouts.RemoveGroupView(r.Context(), BuyerID(r.Context()), id, tenant)
	h.respond(w, r, http.StatusOK, result, err)
}
