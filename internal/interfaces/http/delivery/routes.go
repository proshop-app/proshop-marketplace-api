package delivery

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	detectPath               = "/api/v1/city"
	suggestPath              = "/api/v1/delivery/cities"
	carriersPath             = "/api/v1/delivery/carriers"
	pickupPointsPath         = "/api/v1/delivery/pickup-points"
	checkoutPickupPointsPath = "/api/v1/checkout/{checkoutId}/delivery/pickup-points"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{Method: http.MethodGet, Path: detectPath, Class: httpkit.ReadRequest, Handler: (*Handlers).detect},
	{Method: http.MethodGet, Path: suggestPath, Class: httpkit.ReadRequest, Handler: (*Handlers).suggest},
	{Method: http.MethodGet, Path: carriersPath, Class: httpkit.ReadRequest, Handler: (*Handlers).carriers},
	{Method: http.MethodGet, Path: pickupPointsPath, Class: httpkit.ReadRequest, Handler: (*Handlers).pickupPoints},
	{
		Method:     http.MethodGet,
		Path:       checkoutPickupPointsPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).CheckoutPickupPoints,
		Money:      httpkit.RublesRequired,
	},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
