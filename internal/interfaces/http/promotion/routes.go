package promotion

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	listPath             = "/api/v1/operator/promotion/campaigns"
	campaignPath         = "/api/v1/operator/promotion/campaigns/{id}"
	decidePath           = "/api/v1/operator/promotion/campaigns/{id}/decisions"
	statsPath            = "/api/v1/operator/promotion/campaigns/{id}/stats"
	tenantListPath       = "/api/v1/internal/tenants/{tenantId}/promotion/campaigns"
	tenantCampaignPath   = "/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}"
	tenantDecidePath     = "/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}/submit"
	internalDecidePath   = "/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}/revise"
	legacyDecidePath     = "/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}/stop"
	tenantStatsPath      = "/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}/stats"
	overviewPath         = "/api/v1/operator/promotion/overview"
	placementsPath       = "/api/v1/operator/promotion/placements"
	configurePath        = "/api/v1/operator/promotion/placements/{code}"
	calendarPath         = "/api/v1/operator/promotion/placements/{code}/calendar"
	tenantPlacementsPath = "/api/v1/internal/tenants/{tenantId}/promotion/placements"
	availabilityPath     = "/api/v1/internal/tenants/{tenantId}/promotion/availability"
	sponsoredPath        = "/api/v1/catalog/sponsored"
	sponsoredStoresPath  = "/api/v1/promotion/shops"
	sponsoredBannersPath = "/api/v1/promotion/banners"
	shopCategoriesPath   = "/api/v1/internal/tenants/{tenantId}/promotion/categories"
	eventsPath           = "/api/v1/promotion/events"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{
		Method:     http.MethodGet,
		Path:       listPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).list,
		Money:      httpkit.RublesExceptDelete,
	},
	{
		Method:     http.MethodPost,
		Path:       listPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).create,
		Money:      httpkit.RublesExceptDelete,
	},
	{
		Method:     http.MethodGet,
		Path:       campaignPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).campaign,
		Money:      httpkit.RublesExceptDelete,
	},
	{
		Method:     http.MethodPatch,
		Path:       campaignPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).edit,
		Money:      httpkit.RublesExceptDelete,
	},
	{
		Method:     http.MethodDelete,
		Path:       campaignPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).delete,
		Money:      httpkit.RublesExceptDelete,
	},
	{
		Method:     http.MethodPost,
		Path:       decidePath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).decide,
		Money:      httpkit.RublesExceptGetDelete,
	},
	{
		Method:     http.MethodGet,
		Path:       decidePath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).decisions,
		Money:      httpkit.RublesExceptGetDelete,
	},
	{
		Method:     http.MethodGet,
		Path:       statsPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).stats,
	},
	{
		Method:     http.MethodGet,
		Path:       tenantListPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).list,
	},
	{
		Method:     http.MethodPost,
		Path:       tenantListPath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).create,
	},
	{
		Method:     http.MethodGet,
		Path:       tenantCampaignPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).campaign,
	},
	{
		Method:     http.MethodPatch,
		Path:       tenantCampaignPath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).edit,
	},
	{
		Method:     http.MethodDelete,
		Path:       tenantCampaignPath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).delete,
	},
	{
		Method:     http.MethodPost,
		Path:       tenantDecidePath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).decide,
	},
	{
		Method:     http.MethodPost,
		Path:       internalDecidePath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).decide,
	},
	{
		Method:     http.MethodPost,
		Path:       legacyDecidePath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).decide,
	},
	{
		Method:     http.MethodGet,
		Path:       tenantStatsPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).stats,
	},
	{
		Method:     http.MethodGet,
		Path:       overviewPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).overview,
		Money:      httpkit.RublesExceptDelete,
	},
	{
		Method:     http.MethodGet,
		Path:       placementsPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).placements,
		Money:      httpkit.RublesExceptDelete,
	},
	{
		Method:     http.MethodPut,
		Path:       configurePath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).configure,
		Money:      httpkit.RublesExceptDelete,
	},
	{
		Method:     http.MethodGet,
		Path:       calendarPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).calendar,
	},
	{
		Method:     http.MethodGet,
		Path:       tenantPlacementsPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).placements,
	},
	{
		Method:     http.MethodGet,
		Path:       availabilityPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).availability,
	},
	{
		Method:  http.MethodGet,
		Path:    sponsoredPath,
		Class:   httpkit.ReadRequest,
		Handler: (*Handlers).Sponsored,
		Money:   httpkit.RublesRequired,
	},
	{
		Method:  http.MethodGet,
		Path:    sponsoredStoresPath,
		Class:   httpkit.ReadRequest,
		Handler: (*Handlers).SponsoredStores,
		Money:   httpkit.RublesRequired,
	},
	{
		Method:  http.MethodGet,
		Path:    sponsoredBannersPath,
		Class:   httpkit.ReadRequest,
		Handler: (*Handlers).SponsoredBanners,
	},
	{
		Method:     http.MethodGet,
		Path:       shopCategoriesPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).shopCategories,
	},
	{Method: http.MethodPost, Path: eventsPath, Class: httpkit.WriteRequest, Handler: (*Handlers).events},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
