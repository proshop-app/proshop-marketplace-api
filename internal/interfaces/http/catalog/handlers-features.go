package catalog

import (
	"net/http"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	catalogview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/view"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Reviews возвращает страницу отзывов предложения.
func (h *Handlers) Reviews(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseOfferID(r.PathValue("offerId"))
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	limit, err := httpkit.IntParam(r.URL.Query().Get("limit"))
	if err != nil {
		httpkit.WriteError(w, r, appcatalog.ErrInvalidQuery.WithMessage("limit должен быть целым числом"))
		return
	}
	offset, err := httpkit.IntParam(r.URL.Query().Get("offset"))
	if err != nil {
		httpkit.WriteError(w, r, appcatalog.ErrInvalidQuery.WithMessage("offset должен быть целым числом"))
		return
	}
	page, err := h.queries.Reviews(r.Context(), id, limit, offset)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", httpkit.PublicCatalogCacheControl)
	httpkit.WriteJSON(w, http.StatusOK, page)
}

// Recommendations возвращает рекомендованные предложения.
func (h *Handlers) Recommendations(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	request := appcatalog.RecommendationRequest{
		Context: values.Get("context"),
		BuyerID: httpkit.BuyerID(r.Context()),
		Region:  values.Get("deliveryRegion"),
	}
	if len(values["viewed"]) > appcatalog.MaxViewedOffers {
		httpkit.WriteError(w, r, appcatalog.ErrInvalidQuery.WithMessage("viewed допускает не больше 20 предложений"))
		return
	}
	for _, value := range values["viewed"] {
		id, err := ids.ParseOfferID(value)
		if err != nil {
			httpkit.WriteError(w, r, appcatalog.ErrInvalidQuery.WithMessage("некорректный viewed"))
			return
		}
		request.Viewed = append(request.Viewed, id)
	}
	var err error
	request.Limit, err = httpkit.IntParam(values.Get("limit"))
	if err != nil {
		httpkit.WriteError(w, r, appcatalog.ErrInvalidQuery.WithMessage("limit должен быть целым числом"))
		return
	}
	if request.Context == appcatalog.RecommendationContextOffer {
		request.OfferID, err = ids.ParseOfferID(values.Get("offerId"))
		if err != nil {
			httpkit.WriteError(w, r, err)
			return
		}
	} else if values.Get("offerId") != "" {
		httpkit.WriteError(w, r, appcatalog.ErrInvalidQuery.WithMessage("offerId допустим только для context=offer"))
		return
	}
	result, err := h.queries.Recommend(r.Context(), request)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	body := recommendationsJSON{Items: []catalogview.OfferJSON{}, Reason: result.Reason}
	for _, item := range result.Items {
		body.Items = append(body.Items, catalogview.Offer(item, h.queries))
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpkit.WriteJSON(w, http.StatusOK, body)
}
