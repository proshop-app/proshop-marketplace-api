package reference

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	submitBrandCandidatesPath = "/api/v1/internal/tenants/{tenantId}/brand-candidates"
	summariesPath             = "/api/v1/operator/reference"
	importPackagePath         = "/api/v1/operator/reference/import"
	listPath                  = "/api/v1/operator/reference/{dict}/entries"
	reviewPath                = "/api/v1/operator/reference/{dict}/entries/review"
	getPath                   = "/api/v1/operator/reference/{dict}/entries/{id}"
	discoveryPath             = "/internal/reference"
	internalDiscoveryPath     = "/api/v1/internal/reference"
	batchSnapshotPath         = "/api/v1/internal/reference/snapshots"
	snapshotPath              = "/api/v1/internal/reference/{dict}/snapshot"
	internalGetPath           = "/api/v1/internal/reference/{dict}/entries/{id}"
	legacySnapshotPath        = "/internal/reference/{dict}/snapshot"
	resolvePath               = "/internal/reference/{dict}/resolve"
	legacyListPath            = "/internal/reference/{dict}/entries"
	legacyGetPath             = "/internal/reference/{dict}/entries/{id}"
	mergePath                 = "/internal/reference/{dict}/entries/{id}/merge"
	addAliasPath              = "/internal/reference/{dict}/entries/{id}/aliases"
	removeAliasPath           = "/internal/reference/{dict}/aliases/{id}"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{
		Method:     http.MethodPost,
		Path:       submitBrandCandidatesPath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).submitBrandCandidates,
	},
	{
		Method:     http.MethodGet,
		Path:       summariesPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).summaries,
	},
	{
		Method:     http.MethodPost,
		Path:       importPackagePath,
		Class:      httpkit.ImportRequest,
		Protection: httpkit.ReferenceImport,
		Handler:    (*Handlers).importPackage,
	},
	{
		Method:     http.MethodGet,
		Path:       listPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).list,
	},
	{
		Method:     http.MethodPost,
		Path:       reviewPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).review,
	},
	{
		Method:     http.MethodGet,
		Path:       getPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).get,
	},
	{
		Method:     http.MethodPatch,
		Path:       getPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).update,
	},
	{
		Method:     http.MethodGet,
		Path:       discoveryPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.ReferenceReader,
		Handler:    (*Handlers).discovery,
	},
	{
		Method:     http.MethodGet,
		Path:       internalDiscoveryPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.ReferenceReader,
		Handler:    (*Handlers).discovery,
	},
	{
		Method:     http.MethodPost,
		Path:       batchSnapshotPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.ReferenceReader,
		Handler:    (*Handlers).batchSnapshot,
	},
	{
		Method:     http.MethodGet,
		Path:       snapshotPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.ReferenceReader,
		Handler:    (*Handlers).snapshot,
	},
	{
		Method:     http.MethodGet,
		Path:       internalGetPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.ReferenceReader,
		Handler:    (*Handlers).get,
	},
	{
		Method:     http.MethodGet,
		Path:       legacySnapshotPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.ReferenceReader,
		Handler:    (*Handlers).snapshot,
	},
	{
		Method:     http.MethodPost,
		Path:       resolvePath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.ReferenceReader,
		Handler:    (*Handlers).resolve,
	},
	{
		Method:     http.MethodGet,
		Path:       legacyListPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.ReferenceReader,
		Handler:    (*Handlers).list,
	},
	{
		Method:     http.MethodPost,
		Path:       legacyListPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).create,
	},
	{
		Method:     http.MethodGet,
		Path:       legacyGetPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.ReferenceReader,
		Handler:    (*Handlers).get,
	},
	{
		Method:     http.MethodPatch,
		Path:       legacyGetPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).update,
	},
	{
		Method:     http.MethodPost,
		Path:       mergePath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).merge,
	},
	{
		Method:     http.MethodPost,
		Path:       addAliasPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).addAlias,
	},
	{
		Method:     http.MethodDelete,
		Path:       removeAliasPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).removeAlias,
	},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
