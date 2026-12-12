package reference

import (
	"errors"

	"github.com/prometheus/client_golang/prometheus"
)

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies, registerer prometheus.Registerer) *Handlers {
	h := &Handlers{
		service: deps.Service,
		intake:  deps.Intake,
		resolves: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "marketplace_reference_resolve_total",
				Help: "Разрешения написаний реестра: match, candidates, miss, invalid, error.",
			},
			[]string{"dictionary", "result"},
		),
	}
	if registerer == nil {
		return h
	}
	// маршруты собираются не один раз на реестр метрик: счётчик берётся уже заведённый
	var already prometheus.AlreadyRegisteredError
	switch err := registerer.Register(h.resolves); {
	case errors.As(err, &already):
		if existing, ok := already.ExistingCollector.(*prometheus.CounterVec); ok {
			h.resolves = existing
		}
	case err != nil:
		panic(err)
	}
	return h
}
