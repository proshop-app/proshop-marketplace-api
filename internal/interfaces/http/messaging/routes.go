package messaging

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	outboxFailuresPath = "/api/v1/operator/outbox/failures"
	requeueTasksPath   = "/api/v1/operator/outbox/failures/retry"
	requeueTaskPath    = "/api/v1/operator/outbox/failures/{taskId}/retry"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{
		Method:     http.MethodGet,
		Path:       outboxFailuresPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).outboxFailures,
	},
	{
		Method:     http.MethodPost,
		Path:       requeueTasksPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).requeueTasks,
	},
	{
		Method:     http.MethodPost,
		Path:       requeueTaskPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).requeueTask,
	},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
