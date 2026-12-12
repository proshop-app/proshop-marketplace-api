package health

import (
	"context"
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// Check описывает проверку доступности зависимости.
type Check struct {
	Optional bool
	Name     string
	Probe    func(context.Context) error
}

func (h *Handlers) live(w http.ResponseWriter, r *http.Request) {
	probe(nil, false)(w, r)
}

func (h *Handlers) ready(w http.ResponseWriter, r *http.Request) {
	probe(h.checks, true)(w, r)
}

func (h *Handlers) health(w http.ResponseWriter, r *http.Request) {
	probe(h.checks, false)(w, r)
}

func (h *Handlers) metricsResponse(w http.ResponseWriter, r *http.Request) {
	h.metrics.ServeHTTP(w, r)
}

func (h *Handlers) notFound(w http.ResponseWriter, r *http.Request) {
	httpkit.WriteError(w, r, httpkit.ErrRouteNotFound)
}
