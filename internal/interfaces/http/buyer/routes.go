package buyer

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	profilePath          = "/api/v1/buyer/profile"
	favoritesPath        = "/api/v1/buyer/favorites"
	putSavedFavoritePath = "/api/v1/buyer/favorites/{offerId}"
	watchesPath          = "/api/v1/buyer/price-watches"
	putSavedWatchPath    = "/api/v1/buyer/price-watches/{offerId}"
	subscriptionsPath    = "/api/v1/buyer/subscriptions/shops"
	putSubscriptionPath  = "/api/v1/buyer/subscriptions/shops/{tenantId}"
	regionPath           = "/api/v1/region"
	startPath            = "/api/v1/auth/call"
	checkPath            = "/api/v1/auth/call/check"
	logoutPath           = "/api/v1/auth/logout"
	refreshPath          = "/api/v1/auth/refresh"
	smsruWebhookPath     = "/api/v1/auth/webhooks/smsru"
	mePath               = "/api/v1/me"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{
		Method:     http.MethodGet,
		Path:       profilePath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.PrivateBuyer,
		Handler:    (*Handlers).Profile,
	},
	{
		Method:     http.MethodPatch,
		Path:       profilePath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.PrivateBuyer,
		Handler:    (*Handlers).patchProfile,
	},
	{
		Method:     http.MethodGet,
		Path:       favoritesPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.PrivateBuyer,
		Handler:    (*Handlers).Favorites,
		Money:      httpkit.RublesForGet,
	},
	{
		Method:     http.MethodPut,
		Path:       putSavedFavoritePath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.PrivateBuyer,
		Handler:    (*Handlers).putSavedFavorite,
		Money:      httpkit.RublesForGet,
	},
	{
		Method:     http.MethodDelete,
		Path:       putSavedFavoritePath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.PrivateBuyer,
		Handler:    (*Handlers).deleteSavedFavorite,
		Money:      httpkit.RublesForGet,
	},
	{
		Method:     http.MethodGet,
		Path:       watchesPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.PrivateBuyer,
		Handler:    (*Handlers).Watches,
		Money:      httpkit.RublesExceptDelete,
	},
	{
		Method:     http.MethodPut,
		Path:       putSavedWatchPath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.PrivateBuyer,
		Handler:    (*Handlers).putSavedWatch,
		Money:      httpkit.RublesExceptDelete,
	},
	{
		Method:     http.MethodDelete,
		Path:       putSavedWatchPath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.PrivateBuyer,
		Handler:    (*Handlers).deleteSavedWatch,
		Money:      httpkit.RublesExceptDelete,
	},
	{
		Method:     http.MethodGet,
		Path:       subscriptionsPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.PrivateBuyer,
		Handler:    (*Handlers).subscriptions,
		Money:      httpkit.RublesForGet,
	},
	{
		Method:     http.MethodPut,
		Path:       putSubscriptionPath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.PrivateBuyer,
		Handler:    (*Handlers).putSubscription,
		Money:      httpkit.RublesForGet,
	},
	{
		Method:     http.MethodDelete,
		Path:       putSubscriptionPath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.PrivateBuyer,
		Handler:    (*Handlers).deleteSubscription,
		Money:      httpkit.RublesForGet,
	},
	{
		Method:     http.MethodGet,
		Path:       regionPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.OptionalBuyer,
		Handler:    (*Handlers).region,
	},
	{Method: http.MethodPost, Path: startPath, Class: httpkit.WriteRequest, Handler: (*Handlers).start},
	{Method: http.MethodPost, Path: checkPath, Class: httpkit.WriteRequest, Handler: (*Handlers).check},
	{Method: http.MethodPost, Path: logoutPath, Class: httpkit.WriteRequest, Handler: (*Handlers).logout},
	{Method: http.MethodPost, Path: refreshPath, Class: httpkit.WriteRequest, Handler: (*Handlers).refresh},
	{Method: http.MethodPost, Path: smsruWebhookPath, Class: httpkit.WriteRequest, Handler: (*Handlers).smsruWebhook},
	{Method: http.MethodGet, Path: mePath, Class: httpkit.ReadRequest, Handler: (*Handlers).me},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
