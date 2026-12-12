package http

import (
	"encoding/json"
	"strconv"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

type variantItemJSON struct {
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

type variantBlockJSON struct {
	GroupID   string                     `json:"groupId"`
	Options   []appcatalog.VariantOption `json:"options"`
	Items     []variantItemJSON          `json:"items"`
	Truncated bool                       `json:"truncated"`
}

type priceBucketJSON struct {
	From  httpkit.Rubles `json:"from"`
	To    httpkit.Rubles `json:"to"`
	Count int            `json:"count"`
}

type facetJSON struct {
	Primary bool                `json:"primary"`
	Buckets []priceBucketJSON   `json:"buckets,omitempty"`
	Code    string              `json:"code"`
	Name    string              `json:"name"`
	Type    string              `json:"type"`
	Unit    string              `json:"unit,omitempty"`
	Count   int                 `json:"count"`
	Values  []ports.FacetBucket `json:"values"`
	Min     any                 `json:"min,omitempty"`
	Max     any                 `json:"max,omitempty"`
}

func variantResponse(block *appcatalog.VariantBlock) *variantBlockJSON {
	if block == nil {
		return nil
	}
	result := &variantBlockJSON{
		GroupID:   block.GroupID,
		Options:   block.Options,
		Items:     make([]variantItemJSON, 0, len(block.Items)),
		Truncated: block.Truncated,
	}
	for _, item := range block.Items {
		result.Items = append(result.Items, variantItemJSON{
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

func facetResponses(facets []ports.Facet) ([]facetJSON, error) {
	result := make([]facetJSON, 0, len(facets))
	for _, facet := range facets {
		item := facetJSON{
			Primary: facet.Primary,
			Code:    facet.Code,
			Name:    facet.Name,
			Type:    facet.Type,
			Unit:    facet.Unit,
			Count:   facet.Count,
			Values:  facet.Values,
		}
		if facet.Min != nil {
			item.Min = facet.Min
		}
		if facet.Max != nil {
			item.Max = facet.Max
		}
		if facet.Code == "price" {
			item.Unit = "RUB"
			var err error
			item.Min, err = priceBoundResponse(facet.Min)
			if err != nil {
				return nil, err
			}
			item.Max, err = priceBoundResponse(facet.Max)
			if err != nil {
				return nil, err
			}
			for _, bucket := range facet.Buckets {
				item.Buckets = append(item.Buckets, priceBucketJSON{
					From:  httpkit.Rubles(bucket.From),
					To:    httpkit.Rubles(bucket.To),
					Count: bucket.Count,
				})
			}
		}
		result = append(result, item)
	}
	return result, nil
}

func priceBoundResponse(value *json.Number) (any, error) {
	if value == nil {
		return nil, nil
	}
	kopecks, err := strconv.ParseInt(value.String(), 10, 64)
	if err != nil {
		return nil, err
	}
	return httpkit.Rubles(kopecks), nil
}
