// Package view собирает транспортные представления предложений.
package view

import (
	"time"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// VariantItemJSON содержит состояние и цены варианта товара.
type VariantItemJSON struct {
	ID        string                    `json:"id"`
	URL       string                    `json:"url"`
	Attrs     []appcatalog.VariantValue `json:"attrs"`
	Position  int                       `json:"position"`
	Price     httpkit.Rubles            `json:"price"`
	BasePrice httpkit.Rubles            `json:"basePrice"`
	Available int                       `json:"available"`
	InStock   bool                      `json:"inStock"`
	Image     string                    `json:"image,omitempty"`
}

// VariantBlockJSON содержит варианты товара и значения их осей.
type VariantBlockJSON struct {
	GroupID   string                     `json:"groupId"`
	Options   []appcatalog.VariantOption `json:"options"`
	Items     []VariantItemJSON          `json:"items"`
	Truncated bool                       `json:"truncated"`
}

// VariantGroupJSON содержит публичную ссылку на варианты предложения.
type VariantGroupJSON struct {
	GroupID string `json:"groupId"`
}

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

// OfferJSON — предложение в ответе. Суммы — числовые рубли.
type OfferJSON struct {
	SellersCount      *int                        `json:"sellersCount,omitempty"`
	ItemID            *string                     `json:"itemId,omitempty"`
	Assets            *[]string                   `json:"assets,omitempty"`
	Rating            *catalog.Rating             `json:"rating"`
	Variants          *VariantGroupJSON           `json:"variants,omitempty"`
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

// OfferPresentation добавляет атрибуты предложения в ответ витрины.
type OfferPresentation interface {
	OfferAttributes(ports.OfferDocument) []appcatalog.OfferAttribute
}
