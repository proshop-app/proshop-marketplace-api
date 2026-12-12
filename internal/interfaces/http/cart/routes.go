package cart

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	getPath         = "/api/v1/cart"
	newAddKeyPath   = "/api/v1/cart/add-key"
	addPath         = "/api/v1/cart/lines"
	setQuantityPath = "/api/v1/cart/lines/{offerId}"
	verifyPath      = "/api/v1/cart/verify"
	promoPath       = "/api/v1/cart/groups/{tenantId}/promo-code"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{
		Method:     http.MethodGet,
		Path:       getPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).Get,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodGet,
		Path:       newAddKeyPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).newAddKey,
	},
	{
		Method:     http.MethodPost,
		Path:       addPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).add,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPut,
		Path:       setQuantityPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).setQuantity,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodDelete,
		Path:       setQuantityPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).remove,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPost,
		Path:       verifyPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).Verify,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodPut,
		Path:       promoPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).promo,
		Money:      httpkit.RublesRequired,
	},
	{
		Method:     http.MethodDelete,
		Path:       promoPath,
		Class:      httpkit.CheckoutRequest,
		Protection: httpkit.Buyer,
		Handler:    (*Handlers).promo,
		Money:      httpkit.RublesRequired,
	},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
