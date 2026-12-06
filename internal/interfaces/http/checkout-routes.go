package httpapi

import "net/http"

func checkoutRoutes(deps Deps, checkouts *checkoutHandlers, signedIn, operator routeGuard) []route {
	shipping := &deliveryHandlers{directory: deps.Directory, checkouts: deps.Checkouts}

	return []route{
		{readRequest, http.MethodGet, "/api/v1/delivery/carriers", shipping.carriers},
		{readRequest, http.MethodGet, "/api/v1/delivery/pickup-points", shipping.pickupPoints},
		{checkoutRequest, http.MethodPost, "/api/v1/checkout", signedIn(checkouts.create)},
		{checkoutRequest, http.MethodGet, "/api/v1/checkout/{checkoutId}", signedIn(checkouts.get)},
		{
			checkoutRequest,
			http.MethodGet,
			"/api/v1/checkout/{checkoutId}/delivery/pickup-points",
			signedIn(shipping.checkoutPickupPoints),
		},
		{checkoutRequest, http.MethodPost, "/api/v1/checkout/{checkoutId}/delivery/quotes", signedIn(checkouts.quote)},
		{checkoutRequest, http.MethodPost, "/api/v1/checkout/{checkoutId}/confirm", signedIn(checkouts.confirm)},
		{checkoutRequest, http.MethodPost, "/api/v1/checkout/{checkoutId}/orders", signedIn(checkouts.createOrders)},
		{checkoutRequest, http.MethodPost, "/api/v1/checkout/{checkoutId}/cancel", signedIn(checkouts.cancel)},
		{
			checkoutRequest,
			http.MethodPost,
			"/api/v1/checkout/{checkoutId}/groups/{tenantId}/remove",
			signedIn(checkouts.removeGroup),
		},
		{
			checkoutRequest,
			http.MethodPost,
			"/api/v1/checkout/{checkoutId}/groups/{tenantId}/cancel-order",
			signedIn(checkouts.cancelGroupOrder),
		},
		{
			checkoutRequest,
			http.MethodPost,
			"/api/v1/checkout/{checkoutId}/groups/{tenantId}/return-request",
			signedIn(checkouts.requestReturn),
		},
		{readRequest, http.MethodGet, "/api/v1/orders", signedIn(checkouts.orders)},
		{readRequest, http.MethodGet, "/api/v1/buyer/pickup-history", privateBuyer(signedIn(checkouts.pickupHistory))},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/checkouts", operator(checkouts.operatorList)},
	}
}

func paymentRoutes(checkouts *checkoutHandlers, signedIn routeGuard) []route {
	return []route{
		{checkoutRequest, http.MethodPost, "/api/v1/checkout/{checkoutId}/pay", signedIn(checkouts.pay)},
		{
			checkoutRequest,
			http.MethodGet,
			"/api/v1/payment-stub/{checkoutId}",
			checkouts.paymentBrowser(signedIn(checkouts.paymentStub)),
		},
		{
			checkoutRequest,
			http.MethodPost,
			"/api/v1/payment-stub/{checkoutId}/confirm",
			checkouts.paymentBrowser(signedIn(checkouts.confirmPayment)),
		},
		{
			checkoutRequest,
			http.MethodPost,
			"/api/v1/payment-stub/{checkoutId}/cancel",
			checkouts.paymentBrowser(signedIn(checkouts.cancelPayment)),
		},
		{checkoutRequest, http.MethodGet, "/api/v1/checkout/{checkoutId}/return", signedIn(checkouts.paymentReturn)},
	}
}
