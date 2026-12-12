package http

import (
	"net/http"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type sellerJSON struct {
	Delivery participant.DeliverySettings `json:"delivery"`
	Slug     string                       `json:"slug"`
	Name     string                       `json:"name"`
}

type categoryJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// offerJSON — предложение в ответе. Суммы — числовые рубли.
type offerJSON struct {
	SellersCount      *int                        `json:"sellersCount,omitempty"`
	ItemID            *string                     `json:"itemId,omitempty"`
	Assets            *[]string                   `json:"assets,omitempty"`
	Rating            *catalog.Rating             `json:"rating"`
	Variants          *variantGroupJSON           `json:"variants,omitempty"`
	DeliveryAvailable *bool                       `json:"deliveryAvailable,omitempty"`
	CategoryID        string                      `json:"categoryId"`
	Attributes        []appcatalog.OfferAttribute `json:"attributes"`
	ID                string                      `json:"id"`
	TenantID          string                      `json:"tenantId"`
	ProductID         string                      `json:"productId"`
	Seller            sellerJSON                  `json:"seller"`
	Name              string                      `json:"name"`
	Description       string                      `json:"description,omitempty"`
	Image             string                      `json:"image,omitempty"`
	URL               string                      `json:"url"`
	SKU               string                      `json:"sku,omitempty"`
	Categories        []categoryJSON              `json:"categories"`
	Price             httpkit.Rubles              `json:"price"`
	BasePrice         httpkit.Rubles              `json:"basePrice"`
	Available         int                         `json:"available"`
	InStock           bool                        `json:"inStock"`
	CheckoutAvailable bool                        `json:"checkoutAvailable"`
	UpdatedAt         time.Time                   `json:"updatedAt"`
}

type offerPageJSON struct {
	FacetCategoryID    string               `json:"facetCategoryId,omitempty"`
	AvailableFacetKeys []string             `json:"availableFacetKeys,omitempty"`
	Correction         *offerCorrectionJSON `json:"correction,omitempty"`
	Receipt            string               `json:"receipt,omitempty"`
	Facets             []facetJSON          `json:"facets"`
	Items              []offerJSON          `json:"items"`
	Total              int                  `json:"total"`
	TotalRelation      string               `json:"totalRelation"`
	Limited            bool                 `json:"limited"`
	Limit              int                  `json:"limit"`
	Offset             int                  `json:"offset"`
}

type offerCorrectionJSON struct {
	Query string `json:"query"`
	Kind  string `json:"kind"`
}

type offerPresentation interface {
	OfferAttributes(ports.OfferDocument) []appcatalog.OfferAttribute
}

type catalogHandlers struct {
	queries *appcatalog.Queries
	search  *searchHandlers
}

func toOfferJSON(doc ports.OfferDocument, view offerPresentation) offerJSON {
	out := offerJSON{
		SellersCount: doc.SellersCount,
		Rating:       doc.Rating,
		CategoryID:   doc.CategoryID,
		Attributes:   view.OfferAttributes(doc),
		ID:           doc.ID,
		TenantID:     doc.TenantID,
		ProductID:    doc.ProductID,
		Seller: sellerJSON{
			Slug:     doc.SellerSlug,
			Name:     doc.SellerName,
			Delivery: doc.Delivery.Clone(),
		},
		Name:              doc.Name,
		Image:             doc.Image,
		URL:               doc.URL,
		SKU:               doc.SKU,
		Categories:        make([]categoryJSON, 0, len(doc.Categories)),
		Price:             httpkit.Rubles(doc.Price),
		BasePrice:         httpkit.Rubles(doc.BasePrice),
		Available:         doc.Available,
		InStock:           doc.InStock,
		CheckoutAvailable: doc.CheckoutAvailable,
		UpdatedAt:         doc.UpdatedAt.UTC(),
	}
	for _, c := range doc.Categories {
		out.Categories = append(out.Categories, categoryJSON{ID: c.ID, Name: c.Name, URL: c.URL})
	}

	return out
}

func offerDetailJSON(doc ports.OfferDocument, view offerPresentation) offerJSON {
	out := toOfferJSON(doc, view)
	assets := append([]string{}, doc.Assets...)
	out.ItemID = doc.ItemID
	out.Assets = &assets
	out.Description = doc.Description
	if doc.Variants != nil {
		out.Variants = &variantGroupJSON{GroupID: doc.Variants.GroupID}
	}
	return out
}

// list — выдача: GET /api/v1/catalog/offers?q=&tenant=&category=&priceMin=&priceMax=&inStock=&sort=&limit=&offset=
func (h *catalogHandlers) list(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	observe, requested := values["observe"]
	if requested {
		if len(observe) != 1 || observe[0] != "1" {
			writeError(w, r, appcatalog.ErrInvalidQuery.WithMessage("observe — 1"))
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
	}
	if values.Has("ids") {
		h.listIDs(w, r)
		return
	}

	query, err := parseCatalogOfferQuery(r)
	if err != nil {
		writeError(w, r, err)

		return
	}
	query.Observe = requested && query.Text != "" && h.search.feedback != nil
	if query.Observe {
		query.BuyerKey = h.search.buyerKey(r)
	}
	list, err := h.queries.Search(r.Context(), query)
	if err != nil {
		writeError(w, r, err)

		return
	}
	rememberCatalogFacets(r.Context(), query, list.Facets)
	facets, err := facetResponses(list.Facets)
	if err != nil {
		writeError(w, r, err)
		return
	}
	body := offerPageJSON{
		AvailableFacetKeys: list.AvailableFacetKeys,
		FacetCategoryID:    list.FacetCategoryID,
		Receipt:            list.Receipt,
		Facets:             facets,
		Items:              make([]offerJSON, 0, len(list.Items)),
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
		item := toOfferJSON(card, h.queries)
		annotateDelivery(&item, r)
		body.Items = append(body.Items, item)
	}

	writeOfferPage(w, body)
}

func writeOfferPage(w http.ResponseWriter, body offerPageJSON) {
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", httpkit.PublicCatalogCacheControl)
	}
	httpkit.WriteJSON(w, http.StatusOK, body)
}

// card — карточка: GET /api/v1/catalog/offers/{offerId}
func (h *catalogHandlers) card(w http.ResponseWriter, r *http.Request) {
	if err := validateDeliveryContext(r); err != nil {
		writeError(w, r, err)
		return
	}
	offerID, err := ids.ParseOfferID(r.PathValue("offerId"))
	if err != nil {
		writeError(w, r, err)

		return
	}

	card, err := h.queries.Offer(r.Context(), offerID)
	h.writeCard(w, r, card, err)
}

func (h *catalogHandlers) cardByURL(w http.ResponseWriter, r *http.Request) {
	if err := validateDeliveryContext(r); err != nil {
		writeError(w, r, err)
		return
	}
	card, err := h.queries.OfferByURL(r.Context(), r.PathValue("slug"), r.PathValue("url"))
	h.writeCard(w, r, card, err)
}

func (h *catalogHandlers) writeCard(w http.ResponseWriter, r *http.Request, card ports.OfferDocument, err error) {
	if err != nil {
		writeError(w, r, err)

		return
	}
	body := offerDetailJSON(card, h.queries)
	annotateDelivery(&body, r)
	w.Header().Set("Cache-Control", httpkit.PublicCatalogCacheControl)
	httpkit.WriteJSON(w, http.StatusOK, body)
}

func annotateDelivery(item *offerJSON, r *http.Request) {
	item.DeliveryAvailable = deliveryAvailability(item.Seller.Delivery, r)
}

func deliveryAvailability(delivery participant.DeliverySettings, r *http.Request) *bool {
	carrier, region := r.URL.Query().Get("deliveryCarrier"), r.URL.Query().Get("deliveryRegion")
	if carrier == "" {
		return nil
	}
	allowed := delivery.Allows(carrier, region)
	return &allowed
}

func validateDeliveryContext(r *http.Request) error {
	carrier, region := r.URL.Query().Get("deliveryCarrier"), r.URL.Query().Get("deliveryRegion")
	if (carrier == "") != (region == "") || len(carrier) > 64 || len(region) > 128 {
		return httpkit.ErrInvalidQuery.WithMessage("deliveryCarrier и deliveryRegion передаются вместе")
	}
	return nil
}
