package httpapi

import (
	"net/http"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type promoCodeJSON struct {
	Code string `json:"code"`
}

func (h *cartHandlers) promo(w http.ResponseWriter, r *http.Request) {
	tenant, err := ids.ParseTenantID(r.PathValue("tenantId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	var body promoCodeJSON
	if r.Method == http.MethodPut {
		if err := readJSON(w, r, &body); err != nil {
			writeError(w, r, err)
			return
		}
		if strings.TrimSpace(body.Code) == "" {
			writeError(w, r, cart.ErrPromoInvalid)
			return
		}
	}
	view, err := h.carts.SetPromoView(r.Context(), BuyerID(r.Context()), tenant, body.Code)
	h.respond(w, r, view, err)
}
