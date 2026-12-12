package order

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	ordersPath        = "/api/v1/orders"
	pickupHistoryPath = "/api/v1/buyer/pickup-history"
	operatorListPath  = "/api/v1/operator/checkouts"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{
		Method:     http.MethodGet,
		Path:       ordersPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.PrivateBuyer,
		Handler:    (*Handlers).Orders,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodGet,
		Path:       pickupHistoryPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.PrivateBuyer,
		Handler:    (*Handlers).pickupHistory,
	},
	{
		Method:     http.MethodGet,
		Path:       operatorListPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).OperatorList,
		Money:      httpkit.RublesRequired,
	},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
