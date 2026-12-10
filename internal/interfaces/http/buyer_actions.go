package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (h *checkoutHandlers) cancelGroupOrder(w http.ResponseWriter, r *http.Request) {
	id, err := checkoutPathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	tenant := ids.TenantID(r.PathValue("tenantId"))
	result, err := h.checkouts.CancelPaidOrderView(r.Context(), BuyerID(r.Context()), id, tenant)
	h.respond(w, r, http.StatusOK, result, err)
}
