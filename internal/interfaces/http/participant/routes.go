package participant

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	shopsPath                = "/api/v1/shops"
	shopDirectoryPath        = "/api/v1/shops/directory/snapshot"
	shopPath                 = "/api/v1/shops/{slug}"
	storeCardPath            = "/api/v1/internal/tenants/{tenantId}/store-card"
	syncSettingsPath         = "/api/v1/internal/tenants/{tenantId}/settings/sync"
	moderateCardPath         = "/api/v1/operator/participants/{tenantId}/card/hide"
	operatorModerateCardPath = "/api/v1/operator/participants/{tenantId}/card/hide/{key}"
	participationPath        = "/api/v1/internal/tenants/{tenantId}/participation"
	tenantParticipationPath  = "/api/v1/internal/tenants/{tenantId}/participation/submit"
	returnParticipantPath    = "/api/v1/operator/participants/{tenantId}/return"
	decisionPath             = "/api/v1/operator/participants/{tenantId}/trust"
	decisionsPath            = "/api/v1/operator/participants/{tenantId}/decisions"
	deliveryPath             = "/api/v1/operator/participants/{tenantId}/delivery"
	listPath                 = "/api/v1/operator/participants"
	getPath                  = "/api/v1/operator/participants/{tenantId}"
	operatorDecisionPath     = "/api/v1/operator/participants/{tenantId}/enable"
	decisionDisablePath      = "/api/v1/operator/participants/{tenantId}/disable"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{
		Method:  http.MethodGet,
		Path:    shopsPath,
		Class:   httpkit.ReadRequest,
		Handler: (*Handlers).Shops,
		Money:   httpkit.RublesRequired,
	},
	{Method: http.MethodGet, Path: shopDirectoryPath, Class: httpkit.ReadRequest, Handler: (*Handlers).shopDirectory},
	{
		Method:     http.MethodGet,
		Path:       shopPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.OptionalBuyer,
		Handler:    (*Handlers).Shop,
	},
	{
		Method:     http.MethodGet,
		Path:       storeCardPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).storeCard,
	},
	{
		Method:     http.MethodPost,
		Path:       syncSettingsPath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).syncSettings,
	},
	{
		Method:     http.MethodPost,
		Path:       moderateCardPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).moderateCard,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodDelete,
		Path:       operatorModerateCardPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).moderateCard,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodGet,
		Path:       participationPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).participation,
	},
	{
		Method:     http.MethodPost,
		Path:       tenantParticipationPath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).participation,
	},
	{
		Method:     http.MethodPost,
		Path:       returnParticipantPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).returnParticipant,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPut,
		Path:       decisionPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).decision,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodGet,
		Path:       decisionsPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).decisions,
	},
	{
		Method:     http.MethodPut,
		Path:       deliveryPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).delivery,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodGet,
		Path:       listPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).list,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPost,
		Path:       listPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).create,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodGet,
		Path:       getPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).get,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPost,
		Path:       operatorDecisionPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).decision,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPost,
		Path:       decisionDisablePath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).decision,
		Money:      httpkit.RublesRequired,
	},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
