// Package offerview собирает представление предложения из готового снимка.
package offerview

import (
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
)

const (
	firstSale    = 1
	tenSales     = 10
	hundredSales = 100
)

// BuyerOffer — предложение, как его видит покупатель: продавец — по участию и записи реестра,
// цена, наличие и видимость — catalog.ComposeOffer. Документ поиска и корзина считают его одним
// кодом, поэтому не расходятся. ok=false — магазин не участвует.
func BuyerOffer(state ports.OfferState) (catalog.Offer, bool) {
	if state.Product == nil || state.Participant == nil {
		return catalog.Offer{}, false
	}
	visibility := participant.VisibilityOf(state.Participant, state.Tenant)
	seller := catalog.Seller{
		Slug:              state.Participant.Slug(),
		Name:              state.Participant.Name(),
		Visible:           visibility.Visible,
		CheckoutAvailable: visibility.CheckoutAvailable,
	}
	return catalog.ComposeOffer(state.Product, state.Signals, seller, state.Verdict), true
}

// Document — документ индекса для предложения участника; ok=false — магазин
// не участвует и в индексе ему делать нечего. Скрытое предложение остаётся
// в индексе документом без карточки: так старая запись не всплывёт.
//
// Версия — сумма версий товара, сигналов, участника, реестра и видимости магазина. Каждая
// растёт монотонно, снимок читается одним запросом, поэтому более поздний
// снимок даёт версию не меньше прежней, а равная версия — тот же документ.
func Document(state ports.OfferState) (ports.OfferDocument, bool) {
	offer, ok := BuyerOffer(state)
	if !ok {
		return ports.OfferDocument{}, false
	}
	product := state.Product.State()
	version := state.Product.Version() + state.Participant.Version() + state.ShopVisibilityRevision
	updatedAt := product.UpdatedAt
	if state.Verdict != nil {
		verdict := state.Verdict.State()
		version += verdict.Version
		if verdict.UpdatedAt.After(updatedAt) {
			updatedAt = verdict.UpdatedAt
		}
	}

	if state.Signals != nil {
		version += state.Signals.Version()
		if signalsAt := state.Signals.State().UpdatedAt; signalsAt.After(updatedAt) {
			updatedAt = signalsAt
		}
	}
	if state.Tenant != nil {
		version += state.Tenant.Version()
	}
	doc := ports.OfferDocument{
		ID:        offer.ID.String(),
		TenantID:  string(product.TenantID),
		ProductID: string(product.ProductID),
		UpdatedAt: updatedAt,
		Version:   version,
	}

	if !offer.Visible || state.ShopHidden {
		return doc, true
	}

	doc.SellerSlug = offer.Seller.Slug
	doc.SellerName = offer.Seller.Name
	doc.Delivery = state.Participant.State().Delivery
	doc.Rating = offer.Rating
	doc.SalesTier = salesTier(product.SalesCount)
	doc.Name = offer.Card.Name
	doc.Description = offer.Card.Description
	doc.Image = offer.Card.Image
	doc.Assets = append([]string(nil), offer.Card.Assets...)
	doc.URL = offer.Card.URL
	doc.SKU = offer.Card.SKU
	publication := offer.Card.Publication
	doc.CategoryID = publication.CategoryID
	doc.CategoryPath = publication.CategoryPath
	doc.Attributes = publication.Attributes
	doc.AttributeSearchTerms = publication.AttributeSearchTerms
	doc.AttributeFacetValues = publication.AttributeFacetValues
	doc.Categories = []catalog.Category{{ID: publication.CategoryID, Name: publication.CategoryName}}
	doc.VariantsID = offer.Card.VariantsID
	doc.TileKey = offer.Card.TileKey
	doc.Variants = offer.Card.Variants
	doc.ModelKey = offer.Card.ModelKey
	doc.ModelKeySource = offer.Card.ModelKeySource
	doc.VariantKey = offer.Card.VariantKey
	doc.Price = offer.Price.Kopecks()
	doc.BasePrice = offer.BasePrice.Kopecks()
	doc.Available = offer.Available
	doc.InStock = offer.InStock
	doc.Visible = offer.Visible
	doc.Listed = offer.Listed
	doc.CheckoutAvailable = offer.CheckoutAvailable

	return doc, true
}

func salesTier(count int64) uint8 {
	switch {
	case count >= hundredSales:
		return 3
	case count >= tenSales:
		return 2
	case count >= firstSale:
		return 1
	default:
		return 0
	}
}
