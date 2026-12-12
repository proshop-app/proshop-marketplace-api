package view

import (
	"net/http"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// VariantResponse переводит варианты товара в ответ витрины.
func VariantResponse(block *appcatalog.VariantBlock) *VariantBlockJSON {
	if block == nil {
		return nil
	}
	result := &VariantBlockJSON{
		GroupID:   block.GroupID,
		Options:   block.Options,
		Items:     make([]VariantItemJSON, 0, len(block.Items)),
		Truncated: block.Truncated,
	}
	for _, item := range block.Items {
		result.Items = append(result.Items, VariantItemJSON{
			ID:        item.ID,
			URL:       item.URL,
			Attrs:     item.Attrs,
			Position:  item.Position,
			Price:     httpkit.Rubles(item.Price),
			BasePrice: httpkit.Rubles(item.BasePrice),
			Available: item.Available,
			InStock:   item.InStock,
			Image:     item.Image,
		})
	}
	return result
}

// Offer переводит проекцию предложения в ответ витрины.
func Offer(doc ports.OfferDocument, view OfferPresentation) OfferJSON {
	out := OfferJSON{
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

// OfferDetail добавляет к предложению отличительные поля карточки.
func OfferDetail(doc ports.OfferDocument, view OfferPresentation) OfferJSON {
	out := Offer(doc, view)
	assets := append([]string{}, doc.Assets...)
	out.ItemID = doc.ItemID
	out.Assets = &assets
	out.Description = doc.Description
	if doc.Variants != nil {
		out.Variants = &VariantGroupJSON{GroupID: doc.Variants.GroupID}
	}
	return out
}

// AnnotateDelivery добавляет признак доставки к записи выдачи.
func AnnotateDelivery(item *OfferJSON, r *http.Request) {
	item.DeliveryAvailable = DeliveryAvailability(item.Seller.Delivery, r)
}

// DeliveryAvailability вычисляет видимый покупателю признак доставки.
func DeliveryAvailability(delivery participant.DeliverySettings, r *http.Request) *bool {
	carrier, region := r.URL.Query().Get("deliveryCarrier"), r.URL.Query().Get("deliveryRegion")
	if carrier == "" {
		return nil
	}
	allowed := delivery.Allows(carrier, region)
	return &allowed
}
