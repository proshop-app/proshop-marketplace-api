package checkout

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	createPath           = "/api/v1/checkout"
	getPath              = "/api/v1/checkout/{checkoutId}"
	quotePath            = "/api/v1/checkout/{checkoutId}/delivery/quotes"
	confirmPath          = "/api/v1/checkout/{checkoutId}/confirm"
	createOrdersPath     = "/api/v1/checkout/{checkoutId}/orders"
	cancelPath           = "/api/v1/checkout/{checkoutId}/cancel"
	removeGroupPath      = "/api/v1/checkout/{checkoutId}/groups/{tenantId}/remove"
	cancelGroupOrderPath = "/api/v1/checkout/{checkoutId}/groups/{tenantId}/cancel-order"
	payPath              = "/api/v1/checkout/{checkoutId}/pay"
	paymentStubPath      = "/api/v1/payment-stub/{checkoutId}"
	confirmPaymentPath   = "/api/v1/payment-stub/{checkoutId}/confirm"
	cancelPaymentPath    = "/api/v1/payment-stub/{checkoutId}/cancel"
	paymentReturnPath    = "/api/v1/checkout/{checkoutId}/return"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{
		Method:     http.MethodPost,
		Path:       createPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).create,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodGet,
		Path:       getPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.PrivateBuyer,
		Handler:    (*Handlers).Get,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPost,
		Path:       quotePath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).Quote,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPost,
		Path:       confirmPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).confirm,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPost,
		Path:       createOrdersPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).createOrders,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPost,
		Path:       cancelPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).cancel,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPost,
		Path:       removeGroupPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).removeGroup,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPost,
		Path:       cancelGroupOrderPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).cancelGroupOrder,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPost,
		Path:       payPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).pay,
	},
	{
		Method:     http.MethodGet,
		Path:       paymentStubPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.PaymentBuyer,
		Handler:    (*Handlers).paymentStub,
	},
	{
		Method:     http.MethodPost,
		Path:       confirmPaymentPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.PaymentBuyer,
		Handler:    (*Handlers).confirmPayment,
	},
	{
		Method:     http.MethodPost,
		Path:       cancelPaymentPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.PaymentBuyer,
		Handler:    (*Handlers).cancelPayment,
	},
	{
		Method:     http.MethodGet,
		Path:       paymentReturnPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).paymentReturn,
	},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
