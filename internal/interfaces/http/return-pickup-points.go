package http

import (
	"net/http"
	"net/url"

	appreturns "github.com/proshop-app/proshop-marketplace/internal/application/returns"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type returnCarriersJSON struct {
	ReturnCarriers []delivery.Carrier `json:"returnCarriers"`
}

func (h returnHandlers) carriers(w http.ResponseWriter, r *http.Request) {
	purchase, tenant, err := returnGroupFromPath(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	carriers, err := h.service.Carriers(r.Context(), BuyerID(r.Context()), purchase, tenant)
	returnResponseJSON(w, r, http.StatusOK, returnCarriersJSON{ReturnCarriers: carriers}, err)
}

func (h returnHandlers) pickupPoints(w http.ResponseWriter, r *http.Request) {
	purchase, tenant, err := returnGroupFromPath(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	input, err := returnPickupInput(r.URL.RawQuery)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.service.PickupPoints(r.Context(), BuyerID(r.Context()), purchase, tenant, input)
	returnResponseJSON(w, r, http.StatusOK, page, err)
}

func returnGroupFromPath(r *http.Request) (ids.UUID, ids.TenantID, error) {
	purchase, purchaseErr := ids.ParseUUID(r.PathValue("checkoutId"))
	tenant, tenantErr := ids.ParseTenantID(r.PathValue("tenantId"))
	if purchaseErr != nil || tenantErr != nil {
		return "", "", returns.ErrNotFound
	}
	return purchase, tenant, nil
}

func returnPickupInput(raw string) (appreturns.PickupInput, error) {
	query, err := url.ParseQuery(raw)
	if err != nil {
		return appreturns.PickupInput{}, returns.ErrInput
	}
	for key, values := range query {
		switch key {
		case "carrier", "city", "q", "limit", "cursor":
			if len(values) != 1 || values[0] == "" {
				return appreturns.PickupInput{}, returns.ErrInput
			}
		default:
			return appreturns.PickupInput{}, returns.ErrInput
		}
	}
	return appreturns.PickupInput{
		Carrier: query.Get("carrier"),
		City:    query.Get("city"),
		Search:  query.Get("q"),
		Limit:   query.Get("limit"),
		Cursor:  query.Get("cursor"),
	}, nil
}
