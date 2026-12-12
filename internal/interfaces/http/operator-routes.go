package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

type healthJSON struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks"`
}

func moderationRoutes(deps Deps, operator routeGuard) []route {
	moderation := &moderationHandlers{service: deps.Moderation}

	return []route{
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/moderation/cases", operator(moderation.cases)},
		{httpkit.BackgroundRequest, http.MethodPost, "/api/v1/operator/moderation/cases", operator(moderation.open)},
		{
			httpkit.BackgroundRequest,
			http.MethodPost,
			"/api/v1/operator/moderation/cases/bulk-allow",
			operator(moderation.bulkAllow),
		},
		{
			httpkit.BackgroundRequest,
			http.MethodGet,
			"/api/v1/operator/moderation/cases/bulk-count",
			operator(moderation.bulkCount),
		},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/moderation/cases/{caseId}", operator(moderation.getCase)},
		{
			httpkit.BackgroundRequest,
			http.MethodPost,
			"/api/v1/operator/moderation/cases/{caseId}/allow",
			operator(moderation.decide),
		},
		{
			httpkit.BackgroundRequest,
			http.MethodPost,
			"/api/v1/operator/moderation/cases/{caseId}/reject",
			operator(moderation.decide),
		},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/moderation/offers/{offerId}", operator(moderation.offer)},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/moderation/verdicts", operator(moderation.verdicts)},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/moderation/rules", operator(moderation.rules)},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/moderation/stop-phrases", operator(moderation.phrases)},
		{
			httpkit.BackgroundRequest,
			http.MethodPost,
			"/api/v1/operator/moderation/stop-phrases",
			operator(moderation.addPhrase),
		},
		{
			httpkit.BackgroundRequest,
			http.MethodDelete,
			"/api/v1/operator/moderation/stop-phrases/{key}",
			operator(moderation.removePhrase),
		},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/moderation/reasons", operator(moderation.reasons)},
		{
			httpkit.BackgroundRequest,
			http.MethodPut,
			"/api/v1/operator/moderation/reasons/{code}",
			operator(moderation.putReason),
		},
		{httpkit.BackgroundRequest, http.MethodPost, "/api/v1/operator/moderation/reasons", operator(moderation.addReason)},
	}
}

func operatorRoutes(gateway *operatorHandlers, operator routeGuard) []route {
	return []route{
		{httpkit.BackgroundRequest, http.MethodPost, "/api/v1/operator/session", gateway.login},
		{httpkit.BackgroundRequest, http.MethodPost, "/api/v1/operator/session/refresh", gateway.refresh},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/session", gateway.session},
		{httpkit.BackgroundRequest, http.MethodDelete, "/api/v1/operator/session", gateway.logout},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/outbox/failures", operator(gateway.outboxFailures)},
		{httpkit.BackgroundRequest, http.MethodPost, "/api/v1/operator/outbox/failures/retry", operator(gateway.requeueTasks)},
		{
			httpkit.BackgroundRequest,
			http.MethodPost,
			"/api/v1/operator/outbox/failures/{taskId}/retry",
			operator(gateway.requeueTask),
		},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/updates", operator(gateway.snapshot)},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/updates/arrivals", operator(gateway.arrivals)},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/events", operator(gateway.listEvents)},
		{httpkit.BackgroundRequest, http.MethodPost, "/api/v1/operator/events/{eventId}/retry", operator(gateway.retry)},
		{httpkit.BackgroundRequest, http.MethodPost, "/api/v1/operator/events/{eventId}/resolve", operator(gateway.resolve)},
	}
}

func healthRoutes(deps Deps) []route {
	metrics := func(w http.ResponseWriter, r *http.Request) { deps.Metrics.ServeHTTP(w, r) }

	return []route{
		{httpkit.ReadRequest, http.MethodGet, "/live", health(nil, false)},
		{httpkit.ReadRequest, http.MethodGet, "/ready", health(deps.Checks, true)},
		{httpkit.ReadRequest, http.MethodGet, "/health", health(deps.Checks, false)},
		{httpkit.ReadRequest, http.MethodGet, "/metrics", metrics},
	}
}
