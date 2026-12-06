package httpapi

import (
	"net/http"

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
		{readRequest, "GET", "/api/v1/city", cities.detect},
		{readRequest, "GET", "/api/v1/delivery/cities", cities.suggest},
		{readRequest, http.MethodGet, "/api/v1/buyer/profile", privateBuyer(signedIn(features.profile))},
		{writeRequest, http.MethodPatch, "/api/v1/buyer/profile", privateBuyer(signedIn(features.patchProfile))},
		{readRequest, http.MethodGet, "/api/v1/buyer/favorites", privateBuyer(signedIn(features.favorites))},
		{
			writeRequest,
			http.MethodPut,
			"/api/v1/buyer/favorites/{offerId}",
			privateBuyer(signedIn(features.putSaved(ports.Favorites))),
		},
		{
			writeRequest,
			http.MethodDelete,
			"/api/v1/buyer/favorites/{offerId}",
			privateBuyer(signedIn(features.deleteSaved(ports.Favorites))),
		},
		{readRequest, http.MethodGet, "/api/v1/buyer/price-watches", privateBuyer(signedIn(features.watches))},
		{
			writeRequest,
			http.MethodPut,
			"/api/v1/buyer/price-watches/{offerId}",
			privateBuyer(signedIn(features.putSaved(ports.PriceWatches))),
		},
		{
			writeRequest,
			http.MethodDelete,
			"/api/v1/buyer/price-watches/{offerId}",
			privateBuyer(signedIn(features.deleteSaved(ports.PriceWatches))),
		},
		{
			readRequest,
			http.MethodGet,
			"/api/v1/buyer/subscriptions/shops",
			privateBuyer(signedIn(features.subscriptions)),
		},
		{
			writeRequest,
			http.MethodPut,
			"/api/v1/buyer/subscriptions/shops/{tenantId}",
			privateBuyer(signedIn(features.putSubscription)),
		},
		{
			writeRequest,
			http.MethodDelete,
			"/api/v1/buyer/subscriptions/shops/{tenantId}",
			privateBuyer(signedIn(features.deleteSubscription)),
		},
		{readRequest, http.MethodGet, "/api/v1/region", publicBuyer(deps.Auth, features.region)},
		{writeRequest, http.MethodPost, "/api/v1/auth/call", auth.start},
		{writeRequest, http.MethodPost, "/api/v1/auth/call/check", auth.check},
		{writeRequest, http.MethodPost, "/api/v1/auth/logout", auth.logout},
		{writeRequest, http.MethodPost, "/api/v1/auth/refresh", auth.refresh},
		{writeRequest, http.MethodPost, "/api/v1/auth/webhooks/smsru", auth.smsruWebhook},
		{readRequest, http.MethodGet, "/api/v1/me", auth.me},
	}
}

func cartRoutes(deps Deps, signedIn routeGuard) []route {
	carts := &cartHandlers{carts: deps.Carts}

	return []route{
		{checkoutRequest, http.MethodGet, "/api/v1/cart", signedIn(carts.get)},
		{checkoutRequest, http.MethodGet, "/api/v1/cart/add-key", signedIn(carts.newAddKey)},
		{checkoutRequest, http.MethodPost, "/api/v1/cart/lines", signedIn(carts.add)},
		{checkoutRequest, http.MethodPut, "/api/v1/cart/lines/{offerId}", signedIn(carts.setQuantity)},
		{checkoutRequest, http.MethodDelete, "/api/v1/cart/lines/{offerId}", signedIn(carts.remove)},
		{checkoutRequest, http.MethodPost, "/api/v1/cart/verify", signedIn(carts.verify)},
		{checkoutRequest, http.MethodPut, "/api/v1/cart/groups/{tenantId}/promo-code", signedIn(carts.promo)},
		{checkoutRequest, http.MethodDelete, "/api/v1/cart/groups/{tenantId}/promo-code", signedIn(carts.promo)},
	}
}
