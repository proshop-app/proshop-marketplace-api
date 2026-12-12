package checkout

import (
	"net/http"

	checkoutrequest "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout/request"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (h *Handlers) cancelGroupOrder(w http.ResponseWriter, r *http.Request) {
	id, err := checkoutrequest.CheckoutID(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	tenant := ids.TenantID(r.PathValue("tenantId"))
	result, err := h.checkouts.CancelPaidOrderView(r.Context(), httpkit.BuyerID(r.Context()), id, tenant)
	h.Respond(w, r, http.StatusOK, result, err)
}
