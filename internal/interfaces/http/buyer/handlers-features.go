package buyer

import (
	"net/http"

	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	catalogview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/view"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	participantview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/participant/view"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// Profile возвращает профиль покупателя.
func (h *Handlers) Profile(w http.ResponseWriter, r *http.Request) {
	id := httpkit.BuyerID(r.Context())
	result, err := h.service.Profile(r.Context(), id)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, profileResponse(result))
}

func (h *Handlers) patchProfile(w http.ResponseWriter, r *http.Request) {
	id := httpkit.BuyerID(r.Context())
	var patch appbuyer.ProfilePatch
	if err := httpkit.ReadJSON(w, r, &patch); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	result, err := h.service.PatchProfile(r.Context(), id, patch)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, profileResponse(result))
}

func (h *Handlers) region(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.Region(r.Context(), httpkit.BuyerID(r.Context()), httpkit.ClientIP(r, h.trustedProxies))
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}

// Favorites возвращает страницу избранных предложений.
func (h *Handlers) Favorites(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := httpkit.ParsePage(r.URL.Query(), 20, true)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	if limit < 1 || limit > buyer.FavoritesLimit {
		httpkit.WriteError(w, r, httpkit.ErrInvalidQuery)
		return
	}
	items, total, err := h.service.Favorites(r.Context(), httpkit.BuyerID(r.Context()), limit, offset)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	result := struct {
		Items []favoriteJSON `json:"items"`
		Total int            `json:"total"`
	}{Items: []favoriteJSON{}, Total: total}
	for _, item := range items {
		result.Items = append(result.Items, favoriteJSON{
			OfferJSON: catalogview.Offer(item.Offer, h.presentation),
			Listed:    item.Listed,
		})
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}

// Watches возвращает список отслеживаемых цен.
func (h *Handlers) Watches(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.Saved(r.Context(), httpkit.BuyerID(r.Context()))
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	result := struct {
		Items []watchJSON `json:"items"`
	}{Items: []watchJSON{}}
	for _, item := range items {
		result.Items = append(result.Items, watchJSON{
			Offer:        catalogview.Offer(item.Offer, h.presentation),
			PriceAtWatch: httpkit.Rubles(item.PriceAtWatch),
			CurrentPrice: httpkit.RublesPointer(item.CurrentPrice),
			TargetPrice:  httpkit.RublesPointer(item.TargetPrice),
			Dropped:      item.Dropped,
		})
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}

func (h *Handlers) putSaved(kind ports.SavedKind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		offer, err := ids.ParseOfferID(r.PathValue("offerId"))
		if err != nil {
			httpkit.WriteError(w, r, err)
			return
		}

		var target *money.Money
		if kind == ports.PriceWatches {
			var body targetPriceJSON
			if err := httpkit.ReadJSON(w, r, &body); err != nil {
				httpkit.WriteError(w, r, err)
				return
			}
			if body.TargetPrice != nil {
				v := money.FromKopecks(int64(*body.TargetPrice))
				target = &v
			}
		}
		err = h.service.PutSaved(r.Context(), httpkit.BuyerID(r.Context()), kind, offer, target)
		if err != nil {
			httpkit.WriteError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handlers) deleteSaved(kind ports.SavedKind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		offer, err := ids.ParseOfferID(r.PathValue("offerId"))
		if err == nil {
			err = h.service.DeleteSaved(r.Context(), httpkit.BuyerID(r.Context()), kind, offer.String())
		}
		if err != nil {
			httpkit.WriteError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handlers) subscriptions(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.Subscriptions(r.Context(), httpkit.BuyerID(r.Context()))
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	result := struct {
		Items []participantview.ShopCardJSON `json:"items"`
	}{Items: participantview.ShopCards(items)}
	httpkit.WriteJSON(w, http.StatusOK, result)
}

func (h *Handlers) putSubscription(w http.ResponseWriter, r *http.Request) {
	h.subscription(w, r, ports.Subscribed)
}

func (h *Handlers) deleteSubscription(w http.ResponseWriter, r *http.Request) {
	h.subscription(w, r, ports.Unsubscribed)
}

func (h *Handlers) subscription(w http.ResponseWriter, r *http.Request, state ports.SubscriptionState) {
	tenant, err := ids.ParseTenantID(r.PathValue("tenantId"))
	if err == nil {
		err = h.service.Subscribe(r.Context(), httpkit.BuyerID(r.Context()), tenant, state)
	}
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
