package checkout

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"

	checkoutrequest "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout/request"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (h *Handlers) pay(w http.ResponseWriter, r *http.Request) {
	id, err := checkoutrequest.CheckoutID(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	result, err := h.checkouts.StartPayment(r.Context(), httpkit.BuyerID(r.Context()), id)
	if err != nil {
		h.Respond(w, r, http.StatusOK, result, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]string{"url": "/api/v1/payment-stub/" + string(id)})
}

func (h *Handlers) paymentStub(w http.ResponseWriter, r *http.Request) {
	id, err := checkoutrequest.CheckoutID(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	view, err := h.checkouts.PaymentView(r.Context(), httpkit.BuyerID(r.Context()), id)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	page := paymentPage{
		ReturnURL: view.ReturnURL,
		Amount:    fmt.Sprintf("%d,%02d", view.Amount.Kopecks()/100, view.Amount.Kopecks()%100),
		Path:      "/api/v1/payment-stub/" + string(id),
		Paid:      view.Paid,
	}
	var body bytes.Buffer
	if err := paymentTemplate.Execute(&body, page); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; form-action 'self'; frame-ancestors 'none'")
	_, _ = w.Write(body.Bytes())
}

func (h *Handlers) confirmPayment(w http.ResponseWriter, r *http.Request) {
	h.finishPayment(w, r, true)
}

func (h *Handlers) cancelPayment(w http.ResponseWriter, r *http.Request) {
	h.finishPayment(w, r, false)
}

func (h *Handlers) finishPayment(w http.ResponseWriter, r *http.Request, confirm bool) {
	id, err := checkoutrequest.CheckoutID(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	url, result, err := h.checkouts.FinishPayment(r.Context(), httpkit.BuyerID(r.Context()), id, confirm)
	if err != nil {
		h.Respond(w, r, http.StatusConflict, result, err)
		return
	}
	http.Redirect(w, r, url, http.StatusSeeOther)
}

// PaymentBrowser оформляет ошибки оплаты для браузерной формы.
func (h *Handlers) PaymentBrowser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		response := &paymentResponse{header: make(http.Header)}
		next(response, r)
		var failure paymentFailure
		decodeErr := json.Unmarshal(response.body.Bytes(), &failure)
		hasSnapshot := decodeErr == nil && failure.Checkout != nil
		if response.status < http.StatusBadRequest || hasSnapshot {
			for key, values := range response.header {
				w.Header()[key] = values
			}
			w.WriteHeader(response.status)
			_, _ = w.Write(response.body.Bytes())
			return
		}
		id, _ := ids.ParseUUID(r.PathValue("checkoutId"))
		returnURL := h.checkouts.PaymentReturnURL(id)
		w.Header().Set("Cache-Control", "private, no-store")
		if r.Method == http.MethodPost {
			http.Redirect(w, r, returnURL, http.StatusSeeOther)
			return
		}
		message := "Не удалось открыть кассу"
		if decodeErr == nil && failure.Error.Message != "" {
			message = failure.Error.Message
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(response.status)
		_, _ = fmt.Fprintf(
			w,
			`<!doctype html><html lang="ru"><meta charset="utf-8"><title>Оплата покупки</title>
<p>%s</p><a href="%s">Вернуться к покупке</a></html>`,
			template.HTMLEscapeString(message),
			template.HTMLEscapeString(returnURL),
		)
	}
}
