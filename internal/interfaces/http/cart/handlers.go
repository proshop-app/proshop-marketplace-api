package cart

import (
	"net/http"

	appcart "github.com/proshop-app/proshop-marketplace/internal/application/cart"
	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Respond записывает результат вызова сценария или публичную ошибку.
func (h *Handlers) Respond(w http.ResponseWriter, r *http.Request, view appcart.View, err error) {
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}

	httpkit.LogSellerReadFailures(r.Context(), view.SellerFailures, &appcheckout.ReadDiagnostics{})
	httpkit.WriteJSON(w, http.StatusOK, Response(view))
}

// Get возвращает текущее публичное состояние ресурса.
func (h *Handlers) Get(w http.ResponseWriter, r *http.Request) {
	view, err := h.carts.GetView(r.Context(), httpkit.BuyerID(r.Context()))
	h.Respond(w, r, view, err)
}

func (h *Handlers) newAddKey(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, http.StatusOK, addKeyJSON{Key: h.carts.NewAddKey(httpkit.BuyerID(r.Context()))})
}

func (h *Handlers) add(w http.ResponseWriter, r *http.Request) {
	var body addLineJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	offerID, err := ids.ParseOfferID(body.OfferID)
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	key := r.Header.Get("Idempotency-Key")
	view, err := h.carts.AddOnceView(r.Context(), httpkit.BuyerID(r.Context()), offerID, body.Quantity, key)
	h.Respond(w, r, view, err)
}

func (h *Handlers) setQuantity(w http.ResponseWriter, r *http.Request) {
	var body quantityJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	offerID, err := ids.ParseOfferID(r.PathValue("offerId"))
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	view, err := h.carts.SetQuantityView(r.Context(), httpkit.BuyerID(r.Context()), offerID, body.Quantity)
	h.Respond(w, r, view, err)
}

func (h *Handlers) remove(w http.ResponseWriter, r *http.Request) {
	offerID, err := ids.ParseOfferID(r.PathValue("offerId"))
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	view, err := h.carts.RemoveView(r.Context(), httpkit.BuyerID(r.Context()), offerID)
	h.Respond(w, r, view, err)
}

// Verify перепроверяет состояние корзины по явному запросу.
func (h *Handlers) Verify(w http.ResponseWriter, r *http.Request) {
	view, err := h.carts.VerifyView(r.Context(), httpkit.BuyerID(r.Context()))
	h.Respond(w, r, view, err)
}
