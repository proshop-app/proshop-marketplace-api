package httpapi

import "net/http"

func participantRoutes(deps Deps, machine, operator routeGuard) []route {
	participants := &participantHandlers{service: deps.Participants, buyerFeatures: deps.Features}
	statuses := &statusHandlers{service: deps.Statuses}

	return []route{
		{
			writeRequest,
			http.MethodPost,
			"/api/v1/internal/tenants/{tenantId}/catalog-items/{itemId}/authorize-images",
			machine(itemContentCopyHandler(deps.ItemContentCopy)),
		},
		{readRequest, http.MethodGet, "/api/v1/shops", participants.shops},
		{readRequest, http.MethodGet, shopDirectoryPath, participants.shopDirectory},
		{readRequest, http.MethodGet, "/api/v1/shops/{slug}", publicBuyer(deps.Auth, participants.shop)},
		{
			readRequest,
			http.MethodGet,
			"/api/v1/internal/tenants/{tenantId}/store-card",
			machine(participants.storeCard),
		},
		{
			writeRequest,
			http.MethodPost,
			"/api/v1/internal/tenants/{tenantId}/settings/sync",
			machine(participants.syncSettings),
		},
		{
			backgroundRequest,
			http.MethodPost,
			"/api/v1/operator/participants/{tenantId}/card/hide",
			operator(participants.moderateCard),
		},
		{
			backgroundRequest,
			http.MethodDelete,
			"/api/v1/operator/participants/{tenantId}/card/hide/{key}",
			operator(participants.moderateCard),
		},
		{
			readRequest,
			http.MethodGet,
			"/api/v1/internal/tenants/{tenantId}/participation",
			machine(participants.participation),
		},
		{readRequest, http.MethodGet, "/api/v1/internal/tenants/{tenantId}/status", machine(statuses.get)},
		{
			writeRequest,
			http.MethodPost,
			"/api/v1/internal/tenants/{tenantId}/participation/submit",
			machine(participants.participation),
		},
		{
			backgroundRequest,
			http.MethodPost,
			"/api/v1/operator/participants/{tenantId}/return",
			operator(participants.returnParticipant),
		},
	}
}

func participantModerationRoutes(deps Deps, operator routeGuard) []route {
	participants := &participantHandlers{service: deps.Participants}
	return []route{
		{
			backgroundRequest,
			http.MethodPut,
			"/api/v1/operator/participants/{tenantId}/trust",
			operator(participants.decision),
		},
		{
			backgroundRequest,
			http.MethodGet,
			"/api/v1/operator/participants/{tenantId}/decisions",
			operator(participants.decisions),
		},
		{
			backgroundRequest,
			http.MethodPut,
			"/api/v1/operator/participants/{tenantId}/delivery",
			operator(participants.delivery),
		},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/participants", operator(participants.list)},
		{backgroundRequest, http.MethodPost, "/api/v1/operator/participants", operator(participants.create)},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/participants/{tenantId}", operator(participants.get)},
		{
			backgroundRequest,
			http.MethodPost,
			"/api/v1/operator/participants/{tenantId}/enable",
			operator(participants.decision),
		},
		{
			backgroundRequest,
			http.MethodPost,
			"/api/v1/operator/participants/{tenantId}/disable",
			operator(participants.decision),
		},
	}
}

func promotionCampaignRoutes(promotion *promotionHandlers, operator routeGuard) []route {
	return []route{
		{backgroundRequest, http.MethodGet, "/api/v1/operator/promotion/campaigns", operator(promotion.list)},
		{backgroundRequest, http.MethodPost, "/api/v1/operator/promotion/campaigns", operator(promotion.create)},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/promotion/campaigns/{id}", operator(promotion.campaign)},
		{backgroundRequest, http.MethodPatch, "/api/v1/operator/promotion/campaigns/{id}", operator(promotion.edit)},
		{backgroundRequest, http.MethodDelete, "/api/v1/operator/promotion/campaigns/{id}", operator(promotion.delete)},
		{
			backgroundRequest,
			http.MethodPost,
			"/api/v1/operator/promotion/campaigns/{id}/decisions",
			operator(promotion.decide),
		},
		{
			backgroundRequest,
			http.MethodGet,
			"/api/v1/operator/promotion/campaigns/{id}/decisions",
			operator(promotion.decisions),
		},
		{
			backgroundRequest,
			http.MethodGet,
			"/api/v1/operator/promotion/campaigns/{id}/stats",
			operator(promotion.stats),
		},
	}
}

func tenantCampaignRoutes(promotion *promotionHandlers, machine routeGuard) []route {
	return []route{
		{
			readRequest,
			http.MethodGet,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns",
			machine(promotion.list),
		},
		{
			writeRequest,
			http.MethodPost,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns",
			machine(promotion.create),
		},
		{
			readRequest,
			http.MethodGet,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}",
			machine(promotion.campaign),
		},
		{
			writeRequest,
			http.MethodPatch,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}",
			machine(promotion.edit),
		},
		{
			writeRequest,
			http.MethodDelete,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}",
			machine(promotion.delete),
		},
		{
			writeRequest,
			http.MethodPost,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}/submit",
			machine(promotion.decide),
		},
		{
			writeRequest,
			http.MethodPost,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}/revise",
			machine(promotion.decide),
		},
		{
			writeRequest,
			http.MethodPost,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}/stop",
			machine(promotion.decide),
		},
		{
			readRequest,
			http.MethodGet,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}/stats",
			machine(promotion.stats),
		},
	}
}

func promotionPlacementRoutes(promotion *promotionHandlers, machine, operator routeGuard) []route {
	return []route{
		{backgroundRequest, http.MethodGet, "/api/v1/operator/promotion/overview", operator(promotion.overview)},
		{backgroundRequest, http.MethodGet, "/api/v1/operator/promotion/placements", operator(promotion.placements)},
		{
			backgroundRequest,
			http.MethodPut,
			"/api/v1/operator/promotion/placements/{code}",
			operator(promotion.configure),
		},
		{
			backgroundRequest,
			http.MethodGet,
			"/api/v1/operator/promotion/placements/{code}/calendar",
			operator(promotion.calendar),
		},
		{
			readRequest,
			http.MethodGet,
			"/api/v1/internal/tenants/{tenantId}/promotion/placements",
			machine(promotion.placements),
		},
		{
			readRequest,
			http.MethodGet,
			"/api/v1/internal/tenants/{tenantId}/promotion/availability",
			machine(promotion.availability),
		},
		{readRequest, http.MethodGet, "/api/v1/catalog/sponsored", promotion.sponsored},
		{writeRequest, http.MethodPost, "/api/v1/promotion/events", promotion.events},
	}
}
