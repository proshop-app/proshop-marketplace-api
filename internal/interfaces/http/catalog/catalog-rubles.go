package catalog

import (
	"encoding/json"
	"strconv"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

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
