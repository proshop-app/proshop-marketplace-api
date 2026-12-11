package searchapi

import (
	"encoding/json"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
)

// Offer хранит суммы в целых копейках. Категория и атрибуты — только системные
// коды uno; локальные идентификаторы справочников сюда не передаются.
type category struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

type tileDocument struct {
	Key        string                       `json:"key"`
	HiddenURLs []string                     `json:"hiddenUrls,omitempty"`
	Base       map[string]json.RawMessage   `json:"base,omitempty"`
	Members    []map[string]json.RawMessage `json:"members"`
}

type offerDocument struct {
	VariantContent    *ports.VariantContent        `json:"variantContent,omitempty"`
	Tile              *tileDocument                `json:"tile,omitempty"`
	SalesCount        int64                        `json:"salesCount"`
	FirstPublishedAt  time.Time                    `json:"firstPublishedAt"`
	TileKey           string                       `json:"tileKey,omitempty"`
	Rating            *catalog.Rating              `json:"rating"`
	Variants          *catalog.Variants            `json:"variants,omitempty"`
	ItemID            *string                      `json:"itemId"`
	SellersCount      *int                         `json:"sellersCount,omitempty"`
	VariantKey        string                       `json:"variantKey,omitempty"`
	CategoryPath      []string                     `json:"categoryPath"`
	Delivery          participant.DeliverySettings `json:"delivery"`
	Categories        []category                   `json:"categories"`
	TenantID          string                       `json:"tenantId"`
	ProductID         string                       `json:"productId"`
	SellerSlug        string                       `json:"sellerSlug"`
	SellerName        string                       `json:"sellerName"`
	Name              string                       `json:"name"`
	Description       string                       `json:"description"`
	Image             string                       `json:"image"`
	Assets            []string                     `json:"assets"`
	URL               string                       `json:"url"`
	SKU               string                       `json:"sku"`
	CategoryID        string                       `json:"categoryId"`
	Attributes        []attribute                  `json:"attributes"`
	VariantsID        string                       `json:"variantsId"`
	Price             int64                        `json:"price"`
	BasePrice         int64                        `json:"basePrice"`
	Available         int                          `json:"available"`
	InStock           bool                         `json:"inStock"`
	Visible           bool                         `json:"visible"`
	Listed            bool                         `json:"listed"`
	CheckoutAvailable bool                         `json:"checkoutAvailable"`
	UpdatedAt         time.Time                    `json:"updatedAt"`
	Version           int64                        `json:"version"`
}

type attribute struct {
	FacetValues  []string `json:"facetValues,omitempty"`
	SearchTerms  []string `json:"searchTerms,omitempty"`
	Type         string   `json:"type,omitempty"`
	Key          string   `json:"key"`
	Value        string   `json:"value"`
	NumericValue *float64 `json:"numeric_value,omitempty"`
}

type offerQuery struct {
	ItemID               string                           `json:"itemId,omitempty"`
	FacetTaxonomyVersion int64                            `json:"facetTaxonomyVersion,omitempty"`
	PanelAttributes      bool                             `json:"panelAttributes,omitempty"`
	Exact                bool                             `json:"exact,omitempty"`
	TrackQuery           bool                             `json:"trackQuery"`
	Observe              bool                             `json:"observe,omitempty"`
	BuyerKey             string                           `json:"buyerKey,omitempty"`
	GroupID              string                           `json:"groupId,omitempty"`
	Attributes           map[string]ports.AttributeFilter `json:"attributes"`
	FacetFields          []facetField                     `json:"facetFields"`
	FacetKeys            []string                         `json:"facetKeys,omitempty"`
	PriceHistogram       bool                             `json:"priceHistogram,omitempty"`
	Facets               *[]ports.FacetCode               `json:"facets,omitempty"`
	InStockSet           bool                             `json:"inStockSet"`
	Text                 string                           `json:"text"`
	TenantIDs            []string                         `json:"tenantIds"`
	CategoryID           string                           `json:"categoryId"`
	PriceMin             *int64                           `json:"priceMin"`
	PriceMax             *int64                           `json:"priceMax"`
	InStock              bool                             `json:"inStock"`
	Sort                 string                           `json:"sort"`
	Offset               int                              `json:"offset"`
	Limit                int                              `json:"limit"`
}

type offerPage struct {
	FacetCategoryID    string           `json:"facetCategoryId,omitempty"`
	AvailableFacetKeys []string         `json:"availableFacetKeys,omitempty"`
	Correction         *offerCorrection `json:"correction,omitempty"`
	Receipt            string           `json:"receipt,omitempty"`
	Facets             []ports.Facet    `json:"facets"`
	Total              int              `json:"total"`
	TotalRelation      string           `json:"totalRelation"`
	Limited            bool             `json:"limited"`
	Items              []offerDocument  `json:"items"`
}

type offerCorrection struct {
	Query string `json:"query"`
	Kind  string `json:"kind"`
}

type offerBatch struct {
	ContractVersion int             `json:"contractVersion"`
	Offers          []offerDocument `json:"offers"`
}

type offerAddress struct {
	SellerSlug string `json:"sellerSlug"`
	URL        string `json:"url"`
}

type offerIdentity struct {
	TenantID  string `json:"tenantId"`
	ProductID string `json:"productId"`
}

type facetField struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Type string `json:"type"`
	Unit string `json:"unit,omitempty"`
}
