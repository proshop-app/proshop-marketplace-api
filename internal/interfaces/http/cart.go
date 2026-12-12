package http

import (
	"context"
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	appcart "github.com/proshop-app/proshop-marketplace/internal/application/cart"
	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type cartScenarios interface {
	NewAddKey(ids.UUID) string
	GetView(ctx context.Context, buyerID ids.UUID) (appcart.View, error)
	AddOnceView(
		ctx context.Context,
		buyerID ids.UUID,
		offerID ids.OfferID,
		quantity int,
		key string,
	) (appcart.View, error)
	SetQuantityView(ctx context.Context, buyerID ids.UUID, offerID ids.OfferID, quantity int) (appcart.View, error)
	RemoveView(ctx context.Context, buyerID ids.UUID, offerID ids.OfferID) (appcart.View, error)
	VerifyView(ctx context.Context, buyerID ids.UUID) (appcart.View, error)
	SetPromoView(ctx context.Context, buyerID ids.UUID, tenant ids.TenantID, code string) (appcart.View, error)
}

type cartHandlers struct {
	carts cartScenarios
}

type addKeyJSON struct {
	Key string `json:"key"`
}

type addLineJSON struct {
	OfferID  string `json:"offerId"`
	Quantity int    `json:"quantity"`
}

type quantityJSON struct {
	Quantity int `json:"quantity"`
}

func (h *cartHandlers) respond(w http.ResponseWriter, r *http.Request, view appcart.View, err error) {
	if err != nil {
		writeError(w, r, err)
		return
	}

	logSellerReadFailures(r.Context(), view.SellerFailures, &appcheckout.ReadDiagnostics{})
	httpkit.WriteJSON(w, http.StatusOK, cartResponse(view))
}

func (h *cartHandlers) get(w http.ResponseWriter, r *http.Request) {
	view, err := h.carts.GetView(r.Context(), BuyerID(r.Context()))
	h.respond(w, r, view, err)
}

func (h *cartHandlers) newAddKey(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, http.StatusOK, addKeyJSON{Key: h.carts.NewAddKey(BuyerID(r.Context()))})
}

func (h *cartHandlers) add(w http.ResponseWriter, r *http.Request) {
	var body addLineJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		writeError(w, r, err)

		return
	}

	offerID, err := ids.ParseOfferID(body.OfferID)
	if err != nil {
		writeError(w, r, err)

		return
	}

	key := r.Header.Get("Idempotency-Key")
	view, err := h.carts.AddOnceView(r.Context(), BuyerID(r.Context()), offerID, body.Quantity, key)
	h.respond(w, r, view, err)
}

func (h *cartHandlers) setQuantity(w http.ResponseWriter, r *http.Request) {
	var body quantityJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		writeError(w, r, err)

		return
	}

	offerID, err := ids.ParseOfferID(r.PathValue("offerId"))
	if err != nil {
		writeError(w, r, err)

		return
	}

	view, err := h.carts.SetQuantityView(r.Context(), BuyerID(r.Context()), offerID, body.Quantity)
	h.respond(w, r, view, err)
}

func (h *cartHandlers) remove(w http.ResponseWriter, r *http.Request) {
	offerID, err := ids.ParseOfferID(r.PathValue("offerId"))
	if err != nil {
		writeError(w, r, err)

		return
	}

	view, err := h.carts.RemoveView(r.Context(), BuyerID(r.Context()), offerID)
	h.respond(w, r, view, err)
}

func (h *cartHandlers) verify(w http.ResponseWriter, r *http.Request) {
	view, err := h.carts.VerifyView(r.Context(), BuyerID(r.Context()))
	h.respond(w, r, view, err)
}
