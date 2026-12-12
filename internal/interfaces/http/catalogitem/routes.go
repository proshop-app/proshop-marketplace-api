package catalogitem

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	authorizeImagesPath = "/api/v1/internal/tenants/{tenantId}/catalog-items/{itemId}/authorize-images"
	itemsPath           = "/api/v1/operator/catalog/items"
	detailPath          = "/api/v1/operator/catalog/items/{itemId}"
	offersPath          = "/api/v1/operator/catalog/items/{itemId}/offers"
	mergePath           = "/api/v1/operator/catalog/items/{itemId}/merge"
	jobPath             = "/api/v1/operator/catalog/item-merge-jobs/{jobId}"
	detachPath          = "/api/v1/operator/catalog/items/{itemId}/offers/{tenantId}/{productId}"
	conflictsPath       = "/api/v1/operator/catalog/item-conflicts"
	resolvePath         = "/api/v1/operator/catalog/item-conflicts/{id}/resolve"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{
		Method:     http.MethodPost,
		Path:       authorizeImagesPath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.Machine,
		Handler:    (*Handlers).authorizeImages,
	},
	{
		Method:     http.MethodGet,
		Path:       itemsPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).items,
	},
	{
		Method:     http.MethodGet,
		Path:       detailPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).detail,
	},
	{
		Method:     http.MethodGet,
		Path:       offersPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).offers,
	},
	{
		Method:     http.MethodPatch,
		Path:       detailPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).edit,
	},
	{
		Method:     http.MethodPost,
		Path:       mergePath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).merge,
	},
	{
		Method:     http.MethodGet,
		Path:       jobPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).job,
	},
	{
		Method:     http.MethodDelete,
		Path:       detachPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).detach,
	},
	{
		Method:     http.MethodGet,
		Path:       conflictsPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).conflicts,
	},
	{
		Method:     http.MethodPost,
		Path:       resolvePath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).resolve,
	},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
