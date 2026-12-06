package httpapi

import "net/http"

func referenceRoutes(deps Deps, operator, reader, machine routeGuard) []route {
	registry := newReferenceHandlers(deps.Reference, deps.Registerer)
	synonyms := synonymHandlers{service: deps.Synonyms}

	return []route{
		{
			writeRequest,
			http.MethodPost,
			"/api/v1/internal/tenants/{tenantId}/brand-candidates",
			machine(submitBrandCandidates(deps.CandidateIntake)),
		},
		{backgroundRequest, http.MethodGet, synonymSnapshotPath, reader(synonyms.snapshot)},
		{backgroundRequest, http.MethodGet, operatorSynonymPath + "/rules", operator(synonyms.list)},
		{backgroundRequest, http.MethodPatch, operatorSynonymPath + "/rules/{id}", operator(synonyms.disable)},
		{backgroundRequest, http.MethodGet, operatorSynonymPath + "/stop-list", operator(synonyms.stopList)},
		{backgroundRequest, http.MethodPut, operatorSynonymPath + "/stop-list", operator(synonyms.replaceStopList)},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/reference", operator(registry.summaries)},
		{
			importRequest,
			http.MethodPost,
			"/api/v1/operator/reference/import",
			operator(referenceImportBudget(registry.importPackage)),
		},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/reference/{dict}/entries", operator(registry.list)},
		{
			backgroundRequest,
			http.MethodPost,
			"/api/v1/operator/reference/{dict}/entries/review",
			operator(registry.review),
		},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/reference/{dict}/entries/{id}", operator(registry.get)},
		{
			backgroundRequest,
			http.MethodPatch,
			"/api/v1/operator/reference/{dict}/entries/{id}",
			operator(registry.update),
		},
		{backgroundRequest, http.MethodGet, "/internal/reference", reader(registry.discovery)},
		{backgroundRequest, http.MethodGet, "/api/v1/internal/reference", reader(registry.discovery)},
		{readRequest, http.MethodPost, "/api/v1/internal/reference/snapshots", reader(registry.batchSnapshot)},
		{backgroundRequest, http.MethodGet, "/api/v1/internal/reference/{dict}/snapshot", reader(registry.snapshot)},
		{backgroundRequest, http.MethodGet, "/api/v1/internal/reference/{dict}/entries/{id}", reader(registry.get)},
		{backgroundRequest, http.MethodGet, "/internal/reference/{dict}/snapshot", reader(registry.snapshot)},
		{backgroundRequest, http.MethodPost, "/internal/reference/{dict}/resolve", reader(registry.resolve)},
		{backgroundRequest, http.MethodGet, "/internal/reference/{dict}/entries", reader(registry.list)},
		{backgroundRequest, http.MethodPost, "/internal/reference/{dict}/entries", operator(registry.create)},
		{backgroundRequest, http.MethodGet, "/internal/reference/{dict}/entries/{id}", reader(registry.get)},
		{backgroundRequest, http.MethodPatch, "/internal/reference/{dict}/entries/{id}", operator(registry.update)},
		{backgroundRequest, http.MethodPost, "/internal/reference/{dict}/entries/{id}/merge", operator(registry.merge)},
		{
			backgroundRequest,
			http.MethodPost,
			"/internal/reference/{dict}/entries/{id}/aliases",
			operator(registry.addAlias),
		},
		{
			backgroundRequest,
			http.MethodDelete,
			"/internal/reference/{dict}/aliases/{id}",
			operator(registry.removeAlias),
		},
	}
}
