package catalog

import (
	"net/http"

	catalogquery "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/query"
	catalogview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/view"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func (h *Handlers) listIDs(w http.ResponseWriter, r *http.Request) {
	offerIDs, err := parseOfferIDs(r.URL.Query())
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	if err := catalogquery.ValidateDeliveryContext(r); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	cards, err := h.queries.Offers(r.Context(), offerIDs)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	body := OfferPageJSON{
		Facets:        []facetJSON{},
		Items:         make([]catalogview.OfferJSON, 0, len(cards)),
		Total:         len(cards),
		TotalRelation: "eq",
		Limit:         len(offerIDs),
	}
	for _, card := range cards {
		item := catalogview.Offer(card, h.queries)
		catalogview.AnnotateDelivery(&item, r)
		body.Items = append(body.Items, item)
	}
	writeOfferPage(w, body)
}
