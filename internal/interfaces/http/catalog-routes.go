package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	shopOfferPath      = "/api/v1/shops/{slug}/offers/{url}"
	emptyShopOfferPath = "/api/v1/shops/{slug}/offers"
)

func catalogRoutes(deps Deps) []route {
	search := &searchHandlers{
		feedback:       deps.SearchFeedback,
		keys:           deps.SearchBuyerKeys,
		auth:           deps.Auth,
		trustedProxies: deps.TrustedProxies,
	}
	catalog := &catalogHandlers{
		queries: deps.Catalog,
		search:  search,
	}

	return []route{
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/recommendations", publicBuyer(deps.Auth, catalog.recommendations)},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/catalog/offers/{offerId}/reviews", catalog.reviews},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/catalog/items/{itemId}/sellers", catalog.itemSellers},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/catalog/offers", catalog.list},
		{httpkit.WriteRequest, http.MethodPost, "/api/v1/search/feedback", search.record},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/catalog/offers/{offerId}", catalog.card},
		{httpkit.ReadRequest, http.MethodGet, shopOfferPath, catalog.cardByURL},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/catalog/variants/{tenantId}/{groupId}", catalog.variants},
	}
}

func taxonomyRoutes(deps Deps, operator routeGuard) []route {
	taxonomy := &taxonomyHandlers{service: deps.Taxonomy, catalog: deps.Catalog}

	return []route{
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/taxonomy/dictionary-bindings", taxonomy.dictionaryBindings},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/taxonomy/dictionary-sources", taxonomy.dictionarySources},
		{
			httpkit.BackgroundRequest,
			http.MethodPut,
			"/api/v1/operator/taxonomy/dictionary-bindings/{attributeCode}",
			operator(taxonomy.putDictionaryBinding),
		},
		{
			httpkit.BackgroundRequest,
			http.MethodDelete,
			"/api/v1/operator/taxonomy/dictionary-bindings/{attributeCode}",
			operator(taxonomy.deleteDictionaryBinding),
		},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/taxonomy/categories", taxonomy.categories},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/taxonomy/categories/{id}/schema", taxonomy.schema},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/taxonomy/version", taxonomy.version},
		{
			httpkit.BackgroundRequest,
			http.MethodGet,
			"/api/v1/operator/taxonomy/revalidation-failures",
			operator(taxonomy.revalidationFailures),
		},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/taxonomy", operator(taxonomy.current)},
		{httpkit.BackgroundRequest, http.MethodPut, "/api/v1/operator/taxonomy/{part}", operator(taxonomy.load)},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/taxonomy/{part}", operator(taxonomy.download)},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/taxonomy/attributes", taxonomy.attributes},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/taxonomy/schemas", taxonomy.schemas},
		{
			httpkit.BackgroundRequest,
			http.MethodGet,
			"/api/v1/operator/catalog/offers/{offerId}/publication",
			operator(taxonomy.publication),
		},
	}
}
