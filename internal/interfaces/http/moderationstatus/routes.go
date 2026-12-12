package moderationstatus

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	getPath = "/api/v1/internal/tenants/{tenantId}/status"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{
		Method:     http.MethodGet,
		Path:       getPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).get,
	},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
