package cart

import (
	"net/http"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (h *Handlers) promo(w http.ResponseWriter, r *http.Request) {
	tenant, err := ids.ParseTenantID(r.PathValue("tenantId"))
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	var body promoCodeJSON
	if r.Method == http.MethodPut {
		if err := httpkit.ReadJSON(w, r, &body); err != nil {
			httpkit.WriteError(w, r, err)
			return
		}
		if strings.TrimSpace(body.Code) == "" {
			httpkit.WriteError(w, r, cart.ErrPromoInvalid)
			return
		}
	}
	view, err := h.carts.SetPromoView(r.Context(), httpkit.BuyerID(r.Context()), tenant, body.Code)
	h.Respond(w, r, view, err)
}
