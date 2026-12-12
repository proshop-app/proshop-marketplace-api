package returns

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func (h Handlers) carriers(w http.ResponseWriter, r *http.Request) {
	purchase, tenant, err := returnGroupFromPath(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	carriers, err := h.service.Carriers(r.Context(), httpkit.BuyerID(r.Context()), purchase, tenant)
	httpkit.Respond(w, r, http.StatusOK, returnCarriersJSON{ReturnCarriers: carriers}, err)
}

func (h Handlers) pickupPoints(w http.ResponseWriter, r *http.Request) {
	purchase, tenant, err := returnGroupFromPath(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	input, err := returnPickupInput(r.URL.RawQuery)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	page, err := h.service.PickupPoints(r.Context(), httpkit.BuyerID(r.Context()), purchase, tenant, input)
	httpkit.Respond(w, r, http.StatusOK, page, err)
}
