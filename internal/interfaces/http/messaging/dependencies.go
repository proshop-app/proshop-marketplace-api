// Package messaging обслуживает HTTP-доступ к сбоям фоновых задач.
package messaging

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Dispatcher dispatcherScenarios
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	dispatcher dispatcherScenarios
}

type dispatcherScenarios interface {
	Failures(ctx context.Context, after int64, limit int) ([]ports.TaskFailure, error)
	Requeue(ctx context.Context, request ports.TaskRequeue) ([]int64, error)
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		dispatcher: deps.Dispatcher,
	}
}
