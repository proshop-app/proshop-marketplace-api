package reference

import (
	"encoding/json"

	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
)

type referenceReviewSelection struct {
	Mode        string          `json:"mode"`
	IDs         json.RawMessage `json:"ids"`
	ExcludedIDs json.RawMessage `json:"excludedIds"`
}

type referenceReviewRequest struct {
	Status    reference.Status          `json:"status"`
	Selection *referenceReviewSelection `json:"selection"`
	Reason    json.RawMessage           `json:"reason"`
}

type referenceReviewResponse struct {
	SchemaVersion int    `json:"schemaVersion"`
	Dictionary    string `json:"dictionary"`
	Revision      int64  `json:"revision"`
	Changed       int    `json:"changed"`
}
