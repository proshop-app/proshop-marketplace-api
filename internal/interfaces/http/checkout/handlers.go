package checkout

import (
	"encoding/json"
	"net/http"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	checkoutrequest "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout/request"
	checkoutview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout/view"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// Respond записывает результат вызова сценария или публичную ошибку.
func (h *Handlers) Respond(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	result appcheckout.ViewResult,
	err error,
) {
	if result.View == nil {
		httpkit.WriteError(w, r, err)
		return
	}

	httpkit.LogSellerReadFailures(r.Context(), result.SellerFailures, &result.Diagnostics)
	body := checkoutview.Checkout(*result.View)
	if err != nil {
		writeErrorWithState(w, r, err, &body)
		return
	}

	raw, err := json.Marshal(body)
	if err != nil {
		httpkit.WriteError(w, r, result.Diagnostics.UnreadableResponse(r.Context(), result.View.State, err))
		return
	}
	httpkit.WriteJSONBytes(w, status, raw)
}

// create — покупка из корзины; заголовок Idempotency-Key обязателен.
func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	result, err := h.checkouts.CreateView(r.Context(), httpkit.BuyerID(r.Context()), r.Header.Get("Idempotency-Key"))
	h.Respond(w, r, http.StatusCreated, result, err)
}

// Get возвращает текущее публичное состояние ресурса.
func (h *Handlers) Get(w http.ResponseWriter, r *http.Request) {
	checkoutID, err := checkoutrequest.CheckoutID(r)
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	result, err := h.checkouts.GetView(r.Context(), httpkit.BuyerID(r.Context()), checkoutID)
	h.Respond(w, r, http.StatusOK, result, err)
}

// Quote — выбрать пункт выдачи и посчитать доставку у продавцов.
func (h *Handlers) Quote(w http.ResponseWriter, r *http.Request) {
	checkoutID, err := checkoutrequest.CheckoutID(r)
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	var body quoteRequestJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	carrier, err := delivery.ParseCarrier(body.Carrier)
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	if _, err := delivery.NormalizeCity(body.City); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	result, err := h.checkouts.QuoteView(
		r.Context(),
		httpkit.BuyerID(r.Context()),
		checkoutID,
		carrier,
		body.PickupPointCode,
		body.City,
	)
	h.Respond(w, r, http.StatusOK, result, err)
}

// confirm — перепроверить у магазинов и подтвердить покупку.
func (h *Handlers) confirm(w http.ResponseWriter, r *http.Request) {
	checkoutID, err := checkoutrequest.CheckoutID(r)
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	result, err := h.checkouts.ConfirmView(r.Context(), httpkit.BuyerID(r.Context()), checkoutID)
	h.Respond(w, r, http.StatusOK, result, err)
}

func writeErrorWithState(w http.ResponseWriter, r *http.Request, err error, state *checkoutview.CheckoutJSON) {
	httpkit.WriteErrorWith(w, r, err, func(_ error, body *httpkit.ErrorBody) { body.Checkout = state })
}
