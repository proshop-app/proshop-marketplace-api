package health

import (
	"context"
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

// health проверяет зависимости параллельно в общем бюджете. Вспомогательный
// отказ не закрывает готовую витрину, но остаётся видимым в диагностике.
func probe(checks []Check, readiness bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), checkTimeout)
		defer cancel()
		results := make(chan checkResult, len(checks))
		for _, check := range checks {
			// Паника проверки — отказ зависимости, а не ожидание общего срока проверки.
			safego.Run(
				"http.health-"+check.Name,
				func() error {
					return check.Probe(ctx)
				},
				func(err error) {
					results <- checkResult{check: check, err: err}
				},
			)
		}
		body := healthJSON{Status: "ok", Checks: make(map[string]string, len(checks))}
		status := http.StatusOK
		for range checks {
			select {
			case result := <-results:
				recordCheck(r, &body, &status, result, readiness)
			case <-ctx.Done():
				for _, check := range checks {
					if _, found := body.Checks[check.Name]; !found {
						recordCheck(r, &body, &status, checkResult{check: check, err: ctx.Err()}, readiness)
					}
				}
				httpkit.WriteJSON(w, status, body)
				return
			}
		}
		httpkit.WriteJSON(w, status, body)
	}
}
