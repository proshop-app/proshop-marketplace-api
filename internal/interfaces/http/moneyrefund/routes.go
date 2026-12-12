package moneyrefund

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	listPath   = "/api/v1/operator/money-refunds"
	detailPath = "/api/v1/operator/money-refunds/{id}"
	retryPath  = "/api/v1/operator/money-refunds/{id}/retry"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{
		Method:     http.MethodGet,
		Path:       listPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.PrivateOperator,
		Handler:    (*Handlers).list,
	},
	{
		Method:     http.MethodGet,
		Path:       detailPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.PrivateOperator,
		Handler:    (*Handlers).detail,
	},
	{
		Method:     http.MethodPost,
		Path:       retryPath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.PrivateNamedOperator,
		Handler:    (*Handlers).retry,
	},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
