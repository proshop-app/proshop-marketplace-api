package operator

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	loginPath      = "/api/v1/operator/session"
	refreshPath    = "/api/v1/operator/session/refresh"
	snapshotPath   = "/api/v1/operator/updates"
	arrivalsPath   = "/api/v1/operator/updates/arrivals"
	listEventsPath = "/api/v1/operator/events"
	retryPath      = "/api/v1/operator/events/{eventId}/retry"
	resolvePath    = "/api/v1/operator/events/{eventId}/resolve"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{Method: http.MethodPost, Path: loginPath, Class: httpkit.BackgroundRequest, Handler: (*Handlers).login},
	{Method: http.MethodPost, Path: refreshPath, Class: httpkit.BackgroundRequest, Handler: (*Handlers).refresh},
	{Method: http.MethodGet, Path: loginPath, Class: httpkit.BackgroundRequest, Handler: (*Handlers).session},
	{Method: http.MethodDelete, Path: loginPath, Class: httpkit.BackgroundRequest, Handler: (*Handlers).logout},
	{
		Method:     http.MethodGet,
		Path:       snapshotPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).snapshot,
	},
	{
		Method:     http.MethodGet,
		Path:       arrivalsPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).arrivals,
	},
	{
		Method:     http.MethodGet,
		Path:       listEventsPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).listEvents,
	},
	{
		Method:     http.MethodPost,
		Path:       retryPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).retry,
	},
	{
		Method:     http.MethodPost,
		Path:       resolvePath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).resolve,
	},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
