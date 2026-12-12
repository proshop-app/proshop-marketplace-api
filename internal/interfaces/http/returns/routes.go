package returns

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	submitPath       = "/api/v1/checkout/{checkoutId}/returns"
	getPath          = "/api/v1/checkout/{checkoutId}/returns/{tenantId}/{returnId}"
	pickupPointsPath = "/api/v1/checkout/{checkoutId}/returns/pickup-points/{tenantId}"
	carriersPath     = "/api/v1/checkout/{checkoutId}/returns/carriers/{tenantId}"
	buyerPhotosPath  = "/api/v1/checkout/{checkoutId}/returns/{tenantId}/{returnId}/photos"
	uploadPath       = "/api/v1/checkout/{checkoutId}/returns/uploads/{tenantId}"
	disputesPath     = "/api/v1/operator/return-disputes"
	disputePath      = "/api/v1/operator/return-disputes/{tenantId}/{returnId}"
	photosPath       = "/api/v1/operator/return-disputes/{tenantId}/{returnId}/photos"
	resolvePath      = "/api/v1/operator/return-disputes/{tenantId}/{returnId}/resolve"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{
		Method:     http.MethodPost,
		Path:       submitPath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.PurchaseBuyer,
		Handler:    (*Handlers).submit,
	},
	{
		Method:     http.MethodGet,
		Path:       submitPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.PrivatePurchaseBuyer,
		Handler:    (*Handlers).list,
	},
	{
		Method:     http.MethodGet,
		Path:       getPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.PrivatePurchaseBuyer,
		Handler:    (*Handlers).get,
	},
	{
		Method:     http.MethodGet,
		Path:       pickupPointsPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.AdmittedPurchaseBuyer,
		Handler:    (*Handlers).pickupPoints,
	},
	{
		Method:     http.MethodGet,
		Path:       carriersPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.AdmittedPurchaseBuyer,
		Handler:    (*Handlers).carriers,
	},
	{
		Method:     http.MethodGet,
		Path:       buyerPhotosPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.PurchaseBuyer,
		Handler:    (*Handlers).buyerPhotos,
	},
	{
		Method:     http.MethodPost,
		Path:       uploadPath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.PurchaseBuyer,
		Handler:    (*Handlers).upload,
	},
	{
		Method:     http.MethodGet,
		Path:       disputesPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).disputes,
	},
	{
		Method:     http.MethodGet,
		Path:       disputePath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).dispute,
	},
	{
		Method:     http.MethodGet,
		Path:       photosPath,
		Class:      httpkit.ReadRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).photos,
	},
	{
		Method:     http.MethodPost,
		Path:       resolvePath,
		Class:      httpkit.WriteRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).resolve,
	},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
