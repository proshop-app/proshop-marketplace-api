package health

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	livePath            = "/live"
	readyPath           = "/ready"
	healthPath          = "/health"
	metricsResponsePath = "/metrics"
	notFoundPath        = "/"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{Method: http.MethodGet, Path: livePath, Class: httpkit.ReadRequest, Handler: (*Handlers).live},
	{Method: http.MethodGet, Path: readyPath, Class: httpkit.ReadRequest, Handler: (*Handlers).ready},
	{Method: http.MethodGet, Path: healthPath, Class: httpkit.ReadRequest, Handler: (*Handlers).health},
	{
		Method:  http.MethodGet,
		Path:    metricsResponsePath,
		Class:   httpkit.ReadRequest,
		Handler: (*Handlers).metricsResponse,
	},
	{Path: notFoundPath, Handler: (*Handlers).notFound},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
