package searchfeedback

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	recordPath = "/api/v1/search/feedback"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{Method: http.MethodPost, Path: recordPath, Class: httpkit.WriteRequest, Handler: (*Handlers).record},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
