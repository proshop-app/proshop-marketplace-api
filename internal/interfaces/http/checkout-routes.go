package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func checkoutRoutes(deps Deps, checkouts *checkoutHandlers, signedIn, operator routeGuard) []route {
	shipping := &deliveryHandlers{directory: deps.Directory, checkouts: deps.Checkouts}

	return []route{
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/delivery/carriers", shipping.carriers},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/delivery/pickup-points", shipping.pickupPoints},
		{httpkit.CheckoutRequest, http.MethodPost, "/api/v1/checkout", signedIn(checkouts.create)},
		{httpkit.CheckoutRequest, http.MethodGet, "/api/v1/checkout/{checkoutId}", privateBuyer(signedIn(checkouts.get))},
		{
			httpkit.CheckoutRequest,
			http.MethodGet,
			"/api/v1/checkout/{checkoutId}/delivery/pickup-points",
			signedIn(shipping.checkoutPickupPoints),
		},
		{httpkit.CheckoutRequest, http.MethodPost, "/api/v1/checkout/{checkoutId}/delivery/quotes", signedIn(checkouts.quote)},
		{httpkit.CheckoutRequest, http.MethodPost, "/api/v1/checkout/{checkoutId}/confirm", signedIn(checkouts.confirm)},
		{httpkit.CheckoutRequest, http.MethodPost, "/api/v1/checkout/{checkoutId}/orders", signedIn(checkouts.createOrders)},
		{httpkit.CheckoutRequest, http.MethodPost, "/api/v1/checkout/{checkoutId}/cancel", signedIn(checkouts.cancel)},
		{
			httpkit.CheckoutRequest,
			http.MethodPost,
			"/api/v1/checkout/{checkoutId}/groups/{tenantId}/remove",
			signedIn(checkouts.removeGroup),
		},
		{
			httpkit.CheckoutRequest,
			http.MethodPost,
			"/api/v1/checkout/{checkoutId}/groups/{tenantId}/cancel-order",
			signedIn(checkouts.cancelGroupOrder),
		},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/orders", privateBuyer(signedIn(checkouts.orders))},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/buyer/pickup-history", privateBuyer(signedIn(checkouts.pickupHistory))},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/checkouts", operator(checkouts.operatorList)},
	}
}

func paymentRoutes(checkouts *checkoutHandlers, signedIn routeGuard) []route {
	return []route{
		{httpkit.CheckoutRequest, http.MethodPost, "/api/v1/checkout/{checkoutId}/pay", signedIn(checkouts.pay)},
		{
			httpkit.CheckoutRequest,
			http.MethodGet,
			"/api/v1/payment-stub/{checkoutId}",
			checkouts.paymentBrowser(signedIn(checkouts.paymentStub)),
		},
		{
			httpkit.CheckoutRequest,
			http.MethodPost,
			"/api/v1/payment-stub/{checkoutId}/confirm",
			checkouts.paymentBrowser(signedIn(checkouts.confirmPayment)),
		},
		{
			httpkit.CheckoutRequest,
			http.MethodPost,
			"/api/v1/payment-stub/{checkoutId}/cancel",
			checkouts.paymentBrowser(signedIn(checkouts.cancelPayment)),
		},
		{httpkit.CheckoutRequest, http.MethodGet, "/api/v1/checkout/{checkoutId}/return", signedIn(checkouts.paymentReturn)},
	}
}
