package moderation

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	casesPath          = "/api/v1/operator/moderation/cases"
	bulkAllowPath      = "/api/v1/operator/moderation/cases/bulk-allow"
	bulkCountPath      = "/api/v1/operator/moderation/cases/bulk-count"
	getCasePath        = "/api/v1/operator/moderation/cases/{caseId}"
	decidePath         = "/api/v1/operator/moderation/cases/{caseId}/allow"
	operatorDecidePath = "/api/v1/operator/moderation/cases/{caseId}/reject"
	offerPath          = "/api/v1/operator/moderation/offers/{offerId}"
	verdictsPath       = "/api/v1/operator/moderation/verdicts"
	rulesPath          = "/api/v1/operator/moderation/rules"
	phrasesPath        = "/api/v1/operator/moderation/stop-phrases"
	removePhrasePath   = "/api/v1/operator/moderation/stop-phrases/{key}"
	reasonsPath        = "/api/v1/operator/moderation/reasons"
	putReasonPath      = "/api/v1/operator/moderation/reasons/{code}"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{
		Method:     http.MethodGet,
		Path:       casesPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).cases,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPost,
		Path:       casesPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).open,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPost,
		Path:       bulkAllowPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).bulkAllow,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodGet,
		Path:       bulkCountPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).bulkCount,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodGet,
		Path:       getCasePath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).getCase,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPost,
		Path:       decidePath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).decide,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPost,
		Path:       operatorDecidePath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).decide,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodGet,
		Path:       offerPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).offer,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodGet,
		Path:       verdictsPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).verdicts,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodGet,
		Path:       rulesPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).rules,
	},
	{
		Method:     http.MethodGet,
		Path:       phrasesPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).phrases,
	},
	{
		Method:     http.MethodPost,
		Path:       phrasesPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).addPhrase,
	},
	{
		Method:     http.MethodDelete,
		Path:       removePhrasePath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).removePhrase,
	},
	{
		Method:     http.MethodGet,
		Path:       reasonsPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).reasons,
	},
	{
		Method:     http.MethodPut,
		Path:       putReasonPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).putReason,
	},
	{
		Method:     http.MethodPost,
		Path:       reasonsPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).addReason,
	},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
