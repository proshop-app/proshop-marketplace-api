package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

type buyerFeatureHandlers struct {
	presentation   offerPresentation
	service        *appbuyer.Features
	trustedProxies int
}

type alertsJSON struct {
	PriceDrops int `json:"priceDrops"`
}

type profileJSON struct {
	Name          string              `json:"name"`
	Region        *buyer.Region       `json:"region"`
	PickupPoint   *buyer.Pickup       `json:"pickupPoint"`
	Notifications buyer.Notifications `json:"notifications"`
	Alerts        alertsJSON          `json:"alerts"`
}

type favoriteJSON struct {
	offerJSON
	Listed bool `json:"listed"`
}

type watchJSON struct {
	Offer        offerJSON       `json:"offer"`
	PriceAtWatch httpkit.Rubles  `json:"priceAtWatch"`
	CurrentPrice *httpkit.Rubles `json:"currentPrice"`
	TargetPrice  *httpkit.Rubles `json:"targetPrice,omitempty"`
	Dropped      bool            `json:"dropped"`
}

type targetPriceJSON struct {
	TargetPrice *httpkit.Rubles `json:"targetPrice"`
}

func privateBuyer(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		next(w, r)
	}
}

func (h *buyerFeatureHandlers) profile(w http.ResponseWriter, r *http.Request) {
	id := BuyerID(r.Context())
	result, err := h.service.Profile(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, profileResponse(result))
}

func (h *buyerFeatureHandlers) patchProfile(w http.ResponseWriter, r *http.Request) {
	id := BuyerID(r.Context())
	var patch appbuyer.ProfilePatch
	if err := httpkit.ReadJSON(w, r, &patch); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.service.PatchProfile(r.Context(), id, patch)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, profileResponse(result))
}

func (h *buyerFeatureHandlers) region(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.Region(r.Context(), BuyerID(r.Context()), httpkit.ClientIP(r, h.trustedProxies))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}

func (h *buyerFeatureHandlers) favorites(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := httpkit.ParsePage(r.URL.Query(), 20, true)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if limit < 1 || limit > buyer.FavoritesLimit {
		writeError(w, r, httpkit.ErrInvalidQuery)
		return
	}
	items, total, err := h.service.Favorites(r.Context(), BuyerID(r.Context()), limit, offset)
	if err != nil {
		writeError(w, r, err)
		return
	}
	result := struct {
		Items []favoriteJSON `json:"items"`
		Total int            `json:"total"`
	}{Items: []favoriteJSON{}, Total: total}
	for _, item := range items {
		result.Items = append(result.Items, favoriteJSON{
			offerJSON: toOfferJSON(item.Offer, h.presentation),
			Listed:    item.Listed,
		})
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}

func (h *buyerFeatureHandlers) watches(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.Saved(r.Context(), BuyerID(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	result := struct {
		Items []watchJSON `json:"items"`
	}{Items: []watchJSON{}}
	for _, item := range items {
		result.Items = append(result.Items, watchJSON{
			Offer:        toOfferJSON(item.Offer, h.presentation),
			PriceAtWatch: httpkit.Rubles(item.PriceAtWatch),
			CurrentPrice: httpkit.RublesPointer(item.CurrentPrice),
			TargetPrice:  httpkit.RublesPointer(item.TargetPrice),
			Dropped:      item.Dropped,
		})
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}

func (h *buyerFeatureHandlers) putSaved(kind ports.SavedKind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		offer, err := ids.ParseOfferID(r.PathValue("offerId"))
		if err != nil {
			writeError(w, r, err)
			return
		}

		var target *money.Money
		if kind == ports.PriceWatches {
			var body targetPriceJSON
			if err := httpkit.ReadJSON(w, r, &body); err != nil {
				writeError(w, r, err)
				return
			}
			if body.TargetPrice != nil {
				v := money.FromKopecks(int64(*body.TargetPrice))
				target = &v
			}
		}
		err = h.service.PutSaved(r.Context(), BuyerID(r.Context()), kind, offer, target)
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *buyerFeatureHandlers) deleteSaved(kind ports.SavedKind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		offer, err := ids.ParseOfferID(r.PathValue("offerId"))
		if err == nil {
			err = h.service.DeleteSaved(r.Context(), BuyerID(r.Context()), kind, offer.String())
		}
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *buyerFeatureHandlers) subscriptions(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.Subscriptions(r.Context(), BuyerID(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	result := struct {
		Items []shopCardJSON `json:"items"`
	}{Items: shopCardResponses(items)}
	httpkit.WriteJSON(w, http.StatusOK, result)
}

func (h *buyerFeatureHandlers) putSubscription(w http.ResponseWriter, r *http.Request) {
	h.subscription(w, r, ports.Subscribed)
}

func (h *buyerFeatureHandlers) deleteSubscription(w http.ResponseWriter, r *http.Request) {
	h.subscription(w, r, ports.Unsubscribed)
}

func (h *buyerFeatureHandlers) subscription(w http.ResponseWriter, r *http.Request, state ports.SubscriptionState) {
	tenant, err := ids.ParseTenantID(r.PathValue("tenantId"))
	if err == nil {
		err = h.service.Subscribe(r.Context(), BuyerID(r.Context()), tenant, state)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func profileResponse(view appbuyer.ProfileView) profileJSON {
	return profileJSON{
		Name:          view.Name,
		Region:        view.Region,
		PickupPoint:   view.PickupPoint,
		Notifications: view.Notifications,
		Alerts:        alertsJSON{PriceDrops: view.Alerts.PriceDrops},
	}
}
