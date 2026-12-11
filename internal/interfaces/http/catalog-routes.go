package http

import "net/http"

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
		{readRequest, http.MethodGet, "/api/v1/recommendations", publicBuyer(deps.Auth, catalog.recommendations)},
		{readRequest, http.MethodGet, "/api/v1/catalog/offers/{offerId}/reviews", catalog.reviews},
		{readRequest, http.MethodGet, "/api/v1/catalog/items/{itemId}/sellers", catalog.itemSellers},
		{readRequest, http.MethodGet, "/api/v1/catalog/offers", catalog.list},
		{writeRequest, http.MethodPost, "/api/v1/search/feedback", search.record},
		{readRequest, http.MethodGet, "/api/v1/catalog/offers/{offerId}", catalog.card},
		{readRequest, http.MethodGet, shopOfferPath, catalog.cardByURL},
		{readRequest, http.MethodGet, "/api/v1/catalog/variants/{tenantId}/{groupId}", catalog.variants},
	}
}

func taxonomyRoutes(deps Deps, operator routeGuard) []route {
	taxonomy := &taxonomyHandlers{service: deps.Taxonomy, catalog: deps.Catalog}

	return []route{
		{readRequest, http.MethodGet, "/api/v1/taxonomy/dictionary-bindings", taxonomy.dictionaryBindings},
		{readRequest, http.MethodGet, "/api/v1/taxonomy/dictionary-sources", taxonomy.dictionarySources},
		{
			backgroundRequest,
			http.MethodPut,
			"/api/v1/operator/taxonomy/dictionary-bindings/{attributeCode}",
			operator(taxonomy.putDictionaryBinding),
		},
		{
			backgroundRequest,
			http.MethodDelete,
			"/api/v1/operator/taxonomy/dictionary-bindings/{attributeCode}",
			operator(taxonomy.deleteDictionaryBinding),
		},
		{readRequest, http.MethodGet, "/api/v1/taxonomy/categories", taxonomy.categories},
		{readRequest, http.MethodGet, "/api/v1/taxonomy/categories/{id}/schema", taxonomy.schema},
		{readRequest, http.MethodGet, "/api/v1/taxonomy/version", taxonomy.version},
		{
			backgroundRequest,
			http.MethodGet,
			"/api/v1/operator/taxonomy/revalidation-failures",
			operator(taxonomy.revalidationFailures),
		},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/taxonomy", operator(taxonomy.current)},
		{backgroundRequest, http.MethodPut, "/api/v1/operator/taxonomy/{part}", operator(taxonomy.load)},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/taxonomy/{part}", operator(taxonomy.download)},
		{readRequest, http.MethodGet, "/api/v1/taxonomy/attributes", taxonomy.attributes},
		{readRequest, http.MethodGet, "/api/v1/taxonomy/schemas", taxonomy.schemas},
		{
			backgroundRequest,
			http.MethodGet,
			"/api/v1/operator/catalog/offers/{offerId}/publication",
			operator(taxonomy.publication),
		},
	}
}
