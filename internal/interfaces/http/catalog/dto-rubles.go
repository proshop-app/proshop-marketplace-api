package catalog

import (
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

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
