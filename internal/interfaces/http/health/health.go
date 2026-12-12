package health

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const checkTimeout = 2 * time.Second

type checkResult struct {
	check Check
	err   error
}

func recordCheck(r *http.Request, body *healthJSON, status *int, result checkResult, readiness bool) {
	if result.err == nil {
		body.Checks[result.check.Name] = "ok"
		return
	}
	body.Checks[result.check.Name] = "fail"
	if !readiness || !result.check.Optional {
		body.Status, *status = "unavailable", http.StatusServiceUnavailable
	} else if *status == http.StatusOK {
		body.Status = "degraded"
	}
	httpkit.LoggerFrom(r.Context()).Warn(
		"health: зависимость не отвечает",
		slog.String("check", result.check.Name),
		slog.Any("error", result.err),
	)
}
