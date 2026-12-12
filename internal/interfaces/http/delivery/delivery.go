package delivery

import (
	"net/http"
	"strconv"
	"strings"

	appdelivery "github.com/proshop-app/proshop-marketplace/internal/application/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func pickupQuery(r *http.Request) (appdelivery.PickupQuery, error) {
	values := r.URL.Query()
	if values.Has("tenantId") || values.Has("tenantIds") {
		return appdelivery.PickupQuery{}, httpkit.ErrInvalidQuery
	}
	if len(values["carrier"]) != 1 {
		return appdelivery.PickupQuery{}, delivery.ErrInvalidCarrier
	}
	carrier, err := delivery.ParseCarrier(values.Get("carrier"))
	query := appdelivery.PickupQuery{Carrier: carrier, City: values.Get("city"), Limit: 100}
	if err != nil {
		return query, err
	}
	if values.Has("offset") {
		query.Offset, err = strconv.Atoi(values.Get("offset"))
		if err != nil || query.Offset < 0 {
			return query, httpkit.ErrInvalidQuery
		}
	}
	if values.Has("limit") {
		query.Limit, err = strconv.Atoi(values.Get("limit"))
		if err != nil || query.Limit < 1 || query.Limit > 200 {
			return query, httpkit.ErrInvalidQuery
		}
	}
	if values.Has("bbox") {
		bounds, err := parsePickupBounds(values.Get("bbox"))
		if err != nil {
			return query, err
		}
		query.Bounds = &bounds
		query.Offset, query.Limit = 0, delivery.PickupMapLimit
	}
	return query, nil
}

func writePickupArea(
	w http.ResponseWriter,
	r *http.Request,
	query appdelivery.PickupQuery,
	result delivery.PickupArea,
	err error,
) {
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	httpkit.WriteJSON(
		w,
		http.StatusOK,
		map[string]any{
			"items":      pickupResponse(result.Items),
			"total":      result.Total,
			"refineArea": result.Refine,
			"bounds":     result.Bounds,
			"offset":     query.Offset,
			"limit":      query.Limit,
		},
	)
}

func parsePickupBounds(raw string) (delivery.Bounds, error) {
	var bounds delivery.Bounds
	parts := strings.Split(raw, ",")
	if len(parts) != len(bounds) {
		return bounds, httpkit.ErrInvalidQuery
	}
	for index, value := range parts {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil {
			return bounds, httpkit.ErrInvalidQuery
		}
		bounds[index] = parsed
	}
	if !bounds.Valid() {
		return bounds, httpkit.ErrInvalidQuery
	}
	return bounds, nil
}
