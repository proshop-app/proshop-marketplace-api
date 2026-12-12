package catalog

import (
	"net/http"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	catalogquery "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/query"
	catalogview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/view"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// List — выдача: GET /api/v1/catalog/offers?q=&tenant=&category=&priceMin=&priceMax=&inStock=&sort=&limit=&offset=
func (h *Handlers) List(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	observe, requested := values["observe"]
	if requested {
		if len(observe) != 1 || observe[0] != "1" {
			httpkit.WriteError(w, r, appcatalog.ErrInvalidQuery.WithMessage("observe — 1"))
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
	}
	if values.Has("ids") {
		h.listIDs(w, r)
		return
	}

	query, err := catalogquery.ParseCatalogOfferQuery(r)
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}
	query.Observe = requested && query.Text != "" && h.search.FeedbackEnabled()
	if query.Observe {
		query.BuyerKey = h.search.BuyerKey(r)
	}
	list, err := h.queries.Search(r.Context(), query)
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}
	rememberCatalogFacets(r.Context(), query, list.Facets)
	facets, err := facetResponses(list.Facets)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	body := OfferPageJSON{
		AvailableFacetKeys: list.AvailableFacetKeys,
		FacetCategoryID:    list.FacetCategoryID,
		Receipt:            list.Receipt,
		Facets:             facets,
		Items:              make([]catalogview.OfferJSON, 0, len(list.Items)),
		Total:              list.Total,
		TotalRelation:      list.TotalRelation,
		Limited:            list.Limited,
		Limit:              list.Limit,
		Offset:             query.Offset,
	}
	if list.Correction != nil {
		body.Correction = &offerCorrectionJSON{
			Query: list.Correction.Query,
			Kind:  list.Correction.Kind,
		}
	}
	for _, card := range list.Items {
		item := catalogview.Offer(card, h.queries)
		catalogview.AnnotateDelivery(&item, r)
		body.Items = append(body.Items, item)
	}

	writeOfferPage(w, body)
}

// Card — карточка: GET /api/v1/catalog/offers/{offerId}
func (h *Handlers) Card(w http.ResponseWriter, r *http.Request) {
	if err := catalogquery.ValidateDeliveryContext(r); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	offerID, err := ids.ParseOfferID(r.PathValue("offerId"))
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	card, err := h.queries.Offer(r.Context(), offerID)
	h.writeCard(w, r, card, err)
}

func (h *Handlers) cardByURL(w http.ResponseWriter, r *http.Request) {
	if err := catalogquery.ValidateDeliveryContext(r); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	card, err := h.queries.OfferByURL(r.Context(), r.PathValue("slug"), r.PathValue("url"))
	h.writeCard(w, r, card, err)
}

func (h *Handlers) writeCard(w http.ResponseWriter, r *http.Request, card ports.OfferDocument, err error) {
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}
	body := catalogview.OfferDetail(card, h.queries)
	catalogview.AnnotateDelivery(&body, r)
	w.Header().Set("Cache-Control", httpkit.PublicCatalogCacheControl)
	httpkit.WriteJSON(w, http.StatusOK, body)
}

func writeOfferPage(w http.ResponseWriter, body OfferPageJSON) {
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", httpkit.PublicCatalogCacheControl)
	}
	httpkit.WriteJSON(w, http.StatusOK, body)
}
