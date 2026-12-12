package catalog

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	recommendationsPath     = "/api/v1/recommendations"
	reviewsPath             = "/api/v1/catalog/offers/{offerId}/reviews"
	itemSellersPath         = "/api/v1/catalog/items/{itemId}/sellers"
	listPath                = "/api/v1/catalog/offers"
	cardPath                = "/api/v1/catalog/offers/{offerId}"
	cardByURLPath           = "/api/v1/shops/{slug}/offers/{url}"
	variantsPath            = "/api/v1/catalog/variants/{tenantId}/{groupId}"
	emptyShopOfferPath      = "/api/v1/shops/{slug}/offers"
	emptyShopOfferExactPath = emptyShopOfferPath + "/{$}"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{
		Method:     http.MethodGet,
		Path:       recommendationsPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.OptionalBuyer,
		Handler:    (*Handlers).Recommendations,
		Money:      httpkit.RublesRequired,
	},
	{Method: http.MethodGet, Path: reviewsPath, Class: httpkit.ReadRequest, Handler: (*Handlers).Reviews},
	{
		Method:  http.MethodGet,
		Path:    itemSellersPath,
		Class:   httpkit.ReadRequest,
		Handler: (*Handlers).itemSellers,
		Money:   httpkit.RublesRequired,
	},
	{
		Method:  http.MethodGet,
		Path:    listPath,
		Class:   httpkit.ReadRequest,
		Handler: (*Handlers).List,
		Money:   httpkit.RublesRequired,
	},
	{
		Method:  http.MethodGet,
		Path:    cardPath,
		Class:   httpkit.ReadRequest,
		Handler: (*Handlers).Card,
		Money:   httpkit.RublesRequired,
	},
	{
		Method:  http.MethodGet,
		Path:    cardByURLPath,
		Class:   httpkit.ReadRequest,
		Handler: (*Handlers).cardByURL,
		Money:   httpkit.RublesRequired,
		Aliases: []string{emptyShopOfferPath, emptyShopOfferExactPath},
	},
	{
		Method:  http.MethodGet,
		Path:    variantsPath,
		Class:   httpkit.ReadRequest,
		Handler: (*Handlers).variants,
		Money:   httpkit.RublesRequired,
	},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
