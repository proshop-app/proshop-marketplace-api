package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func referenceRoutes(deps Deps, operator, reader, machine routeGuard) []route {
	registry := newReferenceHandlers(deps.Reference, deps.Registerer)
	synonyms := synonymHandlers{service: deps.Synonyms}

	return []route{
		{
			httpkit.WriteRequest,
			http.MethodPost,
			"/api/v1/internal/tenants/{tenantId}/brand-candidates",
			machine(submitBrandCandidates(deps.CandidateIntake)),
		},
		{httpkit.BackgroundRequest, http.MethodGet, synonymSnapshotPath, reader(synonyms.snapshot)},
		{httpkit.BackgroundRequest, http.MethodGet, operatorSynonymPath + "/rules", operator(synonyms.list)},
		{httpkit.BackgroundRequest, http.MethodPatch, operatorSynonymPath + "/rules/{id}", operator(synonyms.disable)},
		{httpkit.BackgroundRequest, http.MethodGet, operatorSynonymPath + "/stop-list", operator(synonyms.stopList)},
		{httpkit.BackgroundRequest, http.MethodPut, operatorSynonymPath + "/stop-list", operator(synonyms.replaceStopList)},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/reference", operator(registry.summaries)},
		{
			httpkit.ImportRequest,
			http.MethodPost,
			"/api/v1/operator/reference/import",
			operator(referenceImportBudget(registry.importPackage)),
		},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/reference/{dict}/entries", operator(registry.list)},
		{
			httpkit.BackgroundRequest,
			http.MethodPost,
			"/api/v1/operator/reference/{dict}/entries/review",
			operator(registry.review),
		},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/reference/{dict}/entries/{id}", operator(registry.get)},
		{
			httpkit.BackgroundRequest,
			http.MethodPatch,
			"/api/v1/operator/reference/{dict}/entries/{id}",
			operator(registry.update),
		},
		{httpkit.BackgroundRequest, http.MethodGet, "/internal/reference", reader(registry.discovery)},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/internal/reference", reader(registry.discovery)},
		{httpkit.ReadRequest, http.MethodPost, "/api/v1/internal/reference/snapshots", reader(registry.batchSnapshot)},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/internal/reference/{dict}/snapshot", reader(registry.snapshot)},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/internal/reference/{dict}/entries/{id}", reader(registry.get)},
		{httpkit.BackgroundRequest, http.MethodGet, "/internal/reference/{dict}/snapshot", reader(registry.snapshot)},
		{httpkit.BackgroundRequest, http.MethodPost, "/internal/reference/{dict}/resolve", reader(registry.resolve)},
		{httpkit.BackgroundRequest, http.MethodGet, "/internal/reference/{dict}/entries", reader(registry.list)},
		{httpkit.BackgroundRequest, http.MethodPost, "/internal/reference/{dict}/entries", operator(registry.create)},
		{httpkit.BackgroundRequest, http.MethodGet, "/internal/reference/{dict}/entries/{id}", reader(registry.get)},
		{httpkit.BackgroundRequest, http.MethodPatch, "/internal/reference/{dict}/entries/{id}", operator(registry.update)},
		{httpkit.BackgroundRequest, http.MethodPost, "/internal/reference/{dict}/entries/{id}/merge", operator(registry.merge)},
		{
			httpkit.BackgroundRequest,
			http.MethodPost,
			"/internal/reference/{dict}/entries/{id}/aliases",
			operator(registry.addAlias),
		},
		{
			httpkit.BackgroundRequest,
			http.MethodDelete,
			"/internal/reference/{dict}/aliases/{id}",
			operator(registry.removeAlias),
		},
	}
}
