package httpapi

import "net/http"

type healthJSON struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks"`
}

func moderationRoutes(deps Deps, operator routeGuard) []route {
	moderation := &moderationHandlers{service: deps.Moderation}

	return []route{
		{backgroundRequest, http.MethodGet, "/api/v1/operator/moderation/cases", operator(moderation.cases)},
		{backgroundRequest, http.MethodPost, "/api/v1/operator/moderation/cases", operator(moderation.open)},
		{
			backgroundRequest,
			http.MethodPost,
			"/api/v1/operator/moderation/cases/bulk-allow",
			operator(moderation.bulkAllow),
		},
		{
			backgroundRequest,
			http.MethodGet,
			"/api/v1/operator/moderation/cases/bulk-count",
			operator(moderation.bulkCount),
		},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/moderation/cases/{caseId}", operator(moderation.getCase)},
		{
			backgroundRequest,
			http.MethodPost,
			"/api/v1/operator/moderation/cases/{caseId}/allow",
			operator(moderation.decide),
		},
		{
			backgroundRequest,
			http.MethodPost,
			"/api/v1/operator/moderation/cases/{caseId}/reject",
			operator(moderation.decide),
		},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/moderation/offers/{offerId}", operator(moderation.offer)},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/moderation/verdicts", operator(moderation.verdicts)},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/moderation/rules", operator(moderation.rules)},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/moderation/stop-phrases", operator(moderation.phrases)},
		{
			backgroundRequest,
			http.MethodPost,
			"/api/v1/operator/moderation/stop-phrases",
			operator(moderation.addPhrase),
		},
		{
			backgroundRequest,
			http.MethodDelete,
			"/api/v1/operator/moderation/stop-phrases/{key}",
			operator(moderation.removePhrase),
		},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/moderation/reasons", operator(moderation.reasons)},
		{
			backgroundRequest,
			http.MethodPut,
			"/api/v1/operator/moderation/reasons/{code}",
			operator(moderation.putReason),
		},
		{backgroundRequest, http.MethodPost, "/api/v1/operator/moderation/reasons", operator(moderation.addReason)},
	}
}

func operatorRoutes(gateway *operatorHandlers, operator routeGuard) []route {
	return []route{
		{backgroundRequest, http.MethodPost, "/api/v1/operator/session", gateway.login},
		{backgroundRequest, http.MethodPost, "/api/v1/operator/session/refresh", gateway.refresh},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/session", gateway.session},
		{backgroundRequest, http.MethodDelete, "/api/v1/operator/session", gateway.logout},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/outbox/failures", operator(gateway.outboxFailures)},
		{backgroundRequest, http.MethodPost, "/api/v1/operator/outbox/failures/retry", operator(gateway.requeueTasks)},
		{
			backgroundRequest,
			http.MethodPost,
			"/api/v1/operator/outbox/failures/{taskId}/retry",
			operator(gateway.requeueTask),
		},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/updates", operator(gateway.snapshot)},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/updates/arrivals", operator(gateway.arrivals)},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/events", operator(gateway.listEvents)},
		{backgroundRequest, http.MethodPost, "/api/v1/operator/events/{eventId}/retry", operator(gateway.retry)},
		{backgroundRequest, http.MethodPost, "/api/v1/operator/events/{eventId}/resolve", operator(gateway.resolve)},
	}
}

func healthRoutes(deps Deps) []route {
	metrics := func(w http.ResponseWriter, r *http.Request) { deps.Metrics.ServeHTTP(w, r) }

	return []route{
		{readRequest, http.MethodGet, "/live", health(nil, false)},
		{readRequest, http.MethodGet, "/ready", health(deps.Checks, true)},
		{readRequest, http.MethodGet, "/health", health(deps.Checks, false)},
		{readRequest, http.MethodGet, "/metrics", metrics},
	}
}
