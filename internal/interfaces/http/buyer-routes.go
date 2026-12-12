package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

func buyerRoutes(deps Deps, signedIn routeGuard) []route {
	cities := &cityHandlers{service: deps.Cities, trustedProxies: deps.TrustedProxies}
	features := &buyerFeatureHandlers{
		presentation:   deps.Catalog,
		service:        deps.Features,
		trustedProxies: deps.TrustedProxies,
	}
	auth := &authHandlers{auth: deps.Auth, trustedProxies: deps.TrustedProxies}

	return []route{
		{httpkit.ReadRequest, "GET", "/api/v1/city", cities.detect},
		{httpkit.ReadRequest, "GET", "/api/v1/delivery/cities", cities.suggest},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/buyer/profile", privateBuyer(signedIn(features.profile))},
		{httpkit.WriteRequest, http.MethodPatch, "/api/v1/buyer/profile", privateBuyer(signedIn(features.patchProfile))},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/buyer/favorites", privateBuyer(signedIn(features.favorites))},
		{
			httpkit.WriteRequest,
			http.MethodPut,
			"/api/v1/buyer/favorites/{offerId}",
			privateBuyer(signedIn(features.putSaved(ports.Favorites))),
		},
		{
			httpkit.WriteRequest,
			http.MethodDelete,
			"/api/v1/buyer/favorites/{offerId}",
			privateBuyer(signedIn(features.deleteSaved(ports.Favorites))),
		},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/buyer/price-watches", privateBuyer(signedIn(features.watches))},
		{
			httpkit.WriteRequest,
			http.MethodPut,
			"/api/v1/buyer/price-watches/{offerId}",
			privateBuyer(signedIn(features.putSaved(ports.PriceWatches))),
		},
		{
			httpkit.WriteRequest,
			http.MethodDelete,
			"/api/v1/buyer/price-watches/{offerId}",
			privateBuyer(signedIn(features.deleteSaved(ports.PriceWatches))),
		},
		{
			httpkit.ReadRequest,
			http.MethodGet,
			"/api/v1/buyer/subscriptions/shops",
			privateBuyer(signedIn(features.subscriptions)),
		},
		{
			httpkit.WriteRequest,
			http.MethodPut,
			"/api/v1/buyer/subscriptions/shops/{tenantId}",
			privateBuyer(signedIn(features.putSubscription)),
		},
		{
			httpkit.WriteRequest,
			http.MethodDelete,
			"/api/v1/buyer/subscriptions/shops/{tenantId}",
			privateBuyer(signedIn(features.deleteSubscription)),
		},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/region", publicBuyer(deps.Auth, features.region)},
		{httpkit.WriteRequest, http.MethodPost, "/api/v1/auth/call", auth.start},
		{httpkit.WriteRequest, http.MethodPost, "/api/v1/auth/call/check", auth.check},
		{httpkit.WriteRequest, http.MethodPost, "/api/v1/auth/logout", auth.logout},
		{httpkit.WriteRequest, http.MethodPost, "/api/v1/auth/refresh", auth.refresh},
		{httpkit.WriteRequest, http.MethodPost, "/api/v1/auth/webhooks/smsru", auth.smsruWebhook},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/me", auth.me},
	}
}

func cartRoutes(deps Deps, signedIn routeGuard) []route {
	carts := &cartHandlers{carts: deps.Carts}

	return []route{
		{httpkit.CheckoutRequest, http.MethodGet, "/api/v1/cart", signedIn(carts.get)},
		{httpkit.CheckoutRequest, http.MethodGet, "/api/v1/cart/add-key", signedIn(carts.newAddKey)},
		{httpkit.CheckoutRequest, http.MethodPost, "/api/v1/cart/lines", signedIn(carts.add)},
		{httpkit.CheckoutRequest, http.MethodPut, "/api/v1/cart/lines/{offerId}", signedIn(carts.setQuantity)},
		{httpkit.CheckoutRequest, http.MethodDelete, "/api/v1/cart/lines/{offerId}", signedIn(carts.remove)},
		{httpkit.CheckoutRequest, http.MethodPost, "/api/v1/cart/verify", signedIn(carts.verify)},
		{httpkit.CheckoutRequest, http.MethodPut, "/api/v1/cart/groups/{tenantId}/promo-code", signedIn(carts.promo)},
		{httpkit.CheckoutRequest, http.MethodDelete, "/api/v1/cart/groups/{tenantId}/promo-code", signedIn(carts.promo)},
	}
}
