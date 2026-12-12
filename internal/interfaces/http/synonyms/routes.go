package synonyms

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	snapshotPath = "/api/v1/internal/reference/search-synonyms/snapshot"
	listPath     = "/api/v1/operator/reference/search-synonyms/rules"
	disablePath  = "/api/v1/operator/reference/search-synonyms/rules/{id}"
	stopListPath = "/api/v1/operator/reference/search-synonyms/stop-list"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{
		Method:     http.MethodGet,
		Path:       snapshotPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.ReferenceReader,
		Handler:    (*Handlers).snapshot,
	},
	{
		Method:     http.MethodGet,
		Path:       listPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).list,
	},
	{
		Method:     http.MethodPatch,
		Path:       disablePath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).disable,
	},
	{
		Method:     http.MethodGet,
		Path:       stopListPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).stopList,
	},
	{
		Method:     http.MethodPut,
		Path:       stopListPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).replaceStopList,
	},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
