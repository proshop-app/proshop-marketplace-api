package reference

import (
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type resolveRequest struct {
	Text     string `json:"text"`
	TenantID string `json:"tenantId,omitempty"`
}

type matchJSON struct {
	EntryID    ids.UUID         `json:"entryId"`
	Canonical  string           `json:"canonical"`
	AliasKey   string           `json:"aliasKey"`
	Status     reference.Status `json:"status"`
	Scope      string           `json:"scope"`
	Confidence string           `json:"confidence,omitempty"`
	Weight     float64          `json:"weight"`
}

type resolveJSON struct {
	SchemaVersion int         `json:"schemaVersion"`
	Dictionary    string      `json:"dictionary"`
	Revision      int64       `json:"revision"`
	Normalizer    string      `json:"normalizer"`
	Key           string      `json:"key"`
	Match         *matchJSON  `json:"match,omitempty"`
	Candidates    []matchJSON `json:"candidates"`
}
