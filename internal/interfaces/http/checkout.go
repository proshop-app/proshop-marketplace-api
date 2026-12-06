package httpapi

import (
	"context"
	"encoding/json"
	"net/http"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type checkoutScenarios interface {
	CreateView(ctx context.Context, buyerID ids.UUID, rawKey string) (appcheckout.ViewResult, error)
	GetView(ctx context.Context, buyerID, id ids.UUID) (appcheckout.ViewResult, error)
	QuoteView(
		ctx context.Context,
		buyerID, id ids.UUID,
		carrier delivery.Carrier,
		pointCode, city string,
	) (appcheckout.ViewResult, error)
	ConfirmView(ctx context.Context, buyerID, id ids.UUID) (appcheckout.ViewResult, error)
	CreateOrdersView(
		ctx context.Context,
		buyerID, id ids.UUID,
		contact checkout.Contact,
	) (appcheckout.ViewResult, error)
	CancelView(ctx context.Context, buyerID, id ids.UUID) (appcheckout.ViewResult, error)
	RemoveGroupView(ctx context.Context, buyerID, id ids.UUID, tenant ids.TenantID) (appcheckout.ViewResult, error)
	CancelPaidOrderView(ctx context.Context, buyerID, id ids.UUID, tenant ids.TenantID) (appcheckout.ViewResult, error)
	RequestReturnView(
		ctx context.Context,
		buyerID, id ids.UUID,
		tenant ids.TenantID,
		reason checkout.ReturnReason,
	) (appcheckout.ViewResult, error)
	PurchaseViews(
		ctx context.Context,
		buyerID, after ids.UUID,
		encode appcheckout.Encoder,
	) (appcheckout.OrderListView, error)
	OperatorViews(
		ctx context.Context,
		after checkout.ListCursor,
		stuck bool,
		encode appcheckout.Encoder,
	) (appcheckout.OrderListView, error)
	PickupHistory(context.Context, ids.UUID) ([]checkout.Selection, error)
	Get(context.Context, ids.UUID, ids.UUID) (checkout.State, error)
	StartPayment(context.Context, ids.UUID, ids.UUID) (appcheckout.ViewResult, error)
	PaymentView(context.Context, ids.UUID, ids.UUID) (appcheckout.PaymentView, error)
	FinishPayment(context.Context, ids.UUID, ids.UUID, bool) (string, appcheckout.ViewResult, error)
	PaymentReturnURL(ids.UUID) string
}

type checkoutHandlers struct {
	checkouts checkoutScenarios
}

type quoteRequestJSON struct {
	City            string `json:"city"`
	Carrier         string `json:"carrier"`
	PickupPointCode string `json:"pickupPointCode"`
}

func (h *checkoutHandlers) respond(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	result appcheckout.ViewResult,
	err error,
) {
	if result.View == nil {
		writeError(w, r, err)
		return
	}

	logSellerReadFailures(r.Context(), result.SellerFailures, &result.Diagnostics)
	body := checkoutResponse(*result.View)
	if err != nil {
		writeErrorWithState(w, r, err, &body, nil)
		return
	}

	raw, err := json.Marshal(body)
	if err != nil {
		writeError(w, r, result.Diagnostics.UnreadableResponse(r.Context(), result.View.State, err))
		return
	}
	writeJSONBytes(w, status, raw)
}

// create — покупка из корзины; заголовок Idempotency-Key обязателен.
func (h *checkoutHandlers) create(w http.ResponseWriter, r *http.Request) {
	result, err := h.checkouts.CreateView(r.Context(), BuyerID(r.Context()), r.Header.Get("Idempotency-Key"))
	h.respond(w, r, http.StatusCreated, result, err)
}

func (h *checkoutHandlers) get(w http.ResponseWriter, r *http.Request) {
	checkoutID, err := checkoutPathID(r)
	if err != nil {
		writeError(w, r, err)

		return
	}

	result, err := h.checkouts.GetView(r.Context(), BuyerID(r.Context()), checkoutID)
	h.respond(w, r, http.StatusOK, result, err)
}

// quote — выбрать пункт выдачи и посчитать доставку у продавцов.
func (h *checkoutHandlers) quote(w http.ResponseWriter, r *http.Request) {
	checkoutID, err := checkoutPathID(r)
	if err != nil {
		writeError(w, r, err)

		return
	}

	var body quoteRequestJSON
	if err := readJSON(w, r, &body); err != nil {
		writeError(w, r, err)

		return
	}

	carrier, err := delivery.ParseCarrier(body.Carrier)
	if err != nil {
		writeError(w, r, err)

		return
	}

	if _, err := delivery.NormalizeCity(body.City); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.checkouts.QuoteView(
		r.Context(),
		BuyerID(r.Context()),
		checkoutID,
		carrier,
		body.PickupPointCode,
		body.City,
	)
	h.respond(w, r, http.StatusOK, result, err)
}

// confirm — перепроверить у магазинов и подтвердить покупку.
func (h *checkoutHandlers) confirm(w http.ResponseWriter, r *http.Request) {
	checkoutID, err := checkoutPathID(r)
	if err != nil {
		writeError(w, r, err)

		return
	}

	result, err := h.checkouts.ConfirmView(r.Context(), BuyerID(r.Context()), checkoutID)
	h.respond(w, r, http.StatusOK, result, err)
}
