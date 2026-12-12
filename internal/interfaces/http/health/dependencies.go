// Package health собирает HTTP-ответы о готовности, состоянии и метриках процесса.
package health

import (
	"net/http"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Checks  []Check
	Metrics http.Handler
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	checks  []Check
	metrics http.Handler
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		checks:  deps.Checks,
		metrics: deps.Metrics,
	}
}
