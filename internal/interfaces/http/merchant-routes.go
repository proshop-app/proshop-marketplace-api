package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func participantRoutes(deps Deps, machine, operator routeGuard) []route {
	participants := &participantHandlers{service: deps.Participants, buyerFeatures: deps.Features}
	statuses := &statusHandlers{service: deps.Statuses}

	return []route{
		{
			httpkit.WriteRequest,
			http.MethodPost,
			"/api/v1/internal/tenants/{tenantId}/catalog-items/{itemId}/authorize-images",
			machine(itemContentCopyHandler(deps.ItemContentCopy)),
		},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/shops", participants.shops},
		{httpkit.ReadRequest, http.MethodGet, shopDirectoryPath, participants.shopDirectory},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/shops/{slug}", publicBuyer(deps.Auth, participants.shop)},
		{
			httpkit.ReadRequest,
			http.MethodGet,
			"/api/v1/internal/tenants/{tenantId}/store-card",
			machine(participants.storeCard),
		},
		{
			httpkit.WriteRequest,
			http.MethodPost,
			"/api/v1/internal/tenants/{tenantId}/settings/sync",
			machine(participants.syncSettings),
		},
		{
			httpkit.BackgroundRequest,
			http.MethodPost,
			"/api/v1/operator/participants/{tenantId}/card/hide",
			operator(participants.moderateCard),
		},
		{
			httpkit.BackgroundRequest,
			http.MethodDelete,
			"/api/v1/operator/participants/{tenantId}/card/hide/{key}",
			operator(participants.moderateCard),
		},
		{
			httpkit.ReadRequest,
			http.MethodGet,
			"/api/v1/internal/tenants/{tenantId}/participation",
			machine(participants.participation),
		},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/internal/tenants/{tenantId}/status", machine(statuses.get)},
		{
			httpkit.WriteRequest,
			http.MethodPost,
			"/api/v1/internal/tenants/{tenantId}/participation/submit",
			machine(participants.participation),
		},
		{
			httpkit.BackgroundRequest,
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
			httpkit.BackgroundRequest,
			http.MethodPut,
			"/api/v1/operator/participants/{tenantId}/trust",
			operator(participants.decision),
		},
		{
			httpkit.BackgroundRequest,
			http.MethodGet,
			"/api/v1/operator/participants/{tenantId}/decisions",
			operator(participants.decisions),
		},
		{
			httpkit.BackgroundRequest,
			http.MethodPut,
			"/api/v1/operator/participants/{tenantId}/delivery",
			operator(participants.delivery),
		},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/participants", operator(participants.list)},
		{httpkit.BackgroundRequest, http.MethodPost, "/api/v1/operator/participants", operator(participants.create)},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/participants/{tenantId}", operator(participants.get)},
		{
			httpkit.BackgroundRequest,
			http.MethodPost,
			"/api/v1/operator/participants/{tenantId}/enable",
			operator(participants.decision),
		},
		{
			httpkit.BackgroundRequest,
			http.MethodPost,
			"/api/v1/operator/participants/{tenantId}/disable",
			operator(participants.decision),
		},
	}
}

func promotionCampaignRoutes(promotion *promotionHandlers, operator routeGuard) []route {
	return []route{
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/promotion/campaigns", operator(promotion.list)},
		{httpkit.BackgroundRequest, http.MethodPost, "/api/v1/operator/promotion/campaigns", operator(promotion.create)},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/promotion/campaigns/{id}", operator(promotion.campaign)},
		{httpkit.BackgroundRequest, http.MethodPatch, "/api/v1/operator/promotion/campaigns/{id}", operator(promotion.edit)},
		{httpkit.BackgroundRequest, http.MethodDelete, "/api/v1/operator/promotion/campaigns/{id}", operator(promotion.delete)},
		{
			httpkit.BackgroundRequest,
			http.MethodPost,
			"/api/v1/operator/promotion/campaigns/{id}/decisions",
			operator(promotion.decide),
		},
		{
			httpkit.BackgroundRequest,
			http.MethodGet,
			"/api/v1/operator/promotion/campaigns/{id}/decisions",
			operator(promotion.decisions),
		},
		{
			httpkit.BackgroundRequest,
			http.MethodGet,
			"/api/v1/operator/promotion/campaigns/{id}/stats",
			operator(promotion.stats),
		},
	}
}

func tenantCampaignRoutes(promotion *promotionHandlers, machine routeGuard) []route {
	return []route{
		{
			httpkit.ReadRequest,
			http.MethodGet,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns",
			machine(promotion.list),
		},
		{
			httpkit.WriteRequest,
			http.MethodPost,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns",
			machine(promotion.create),
		},
		{
			httpkit.ReadRequest,
			http.MethodGet,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}",
			machine(promotion.campaign),
		},
		{
			httpkit.WriteRequest,
			http.MethodPatch,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}",
			machine(promotion.edit),
		},
		{
			httpkit.WriteRequest,
			http.MethodDelete,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}",
			machine(promotion.delete),
		},
		{
			httpkit.WriteRequest,
			http.MethodPost,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}/submit",
			machine(promotion.decide),
		},
		{
			httpkit.WriteRequest,
			http.MethodPost,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}/revise",
			machine(promotion.decide),
		},
		{
			httpkit.WriteRequest,
			http.MethodPost,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}/stop",
			machine(promotion.decide),
		},
		{
			httpkit.ReadRequest,
			http.MethodGet,
			"/api/v1/internal/tenants/{tenantId}/promotion/campaigns/{id}/stats",
			machine(promotion.stats),
		},
	}
}

func promotionPlacementRoutes(promotion *promotionHandlers, machine, operator routeGuard) []route {
	return []route{
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/promotion/overview", operator(promotion.overview)},
		{httpkit.BackgroundRequest, http.MethodGet, "/api/v1/operator/promotion/placements", operator(promotion.placements)},
		{
			httpkit.BackgroundRequest,
			http.MethodPut,
			"/api/v1/operator/promotion/placements/{code}",
			operator(promotion.configure),
		},
		{
			httpkit.BackgroundRequest,
			http.MethodGet,
			"/api/v1/operator/promotion/placements/{code}/calendar",
			operator(promotion.calendar),
		},
		{
			httpkit.ReadRequest,
			http.MethodGet,
			"/api/v1/internal/tenants/{tenantId}/promotion/placements",
			machine(promotion.placements),
		},
		{
			httpkit.ReadRequest,
			http.MethodGet,
			"/api/v1/internal/tenants/{tenantId}/promotion/availability",
			machine(promotion.availability),
		},
		{httpkit.ReadRequest, http.MethodGet, "/api/v1/catalog/sponsored", promotion.sponsored},
		{httpkit.WriteRequest, http.MethodPost, "/api/v1/promotion/events", promotion.events},
	}
}
