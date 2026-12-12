package reference

import (
	"encoding/json"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type referenceAliasJSON struct {
	ID     ids.UUID            `json:"id"`
	Text   string              `json:"text"`
	Key    string              `json:"key"`
	Kind   reference.AliasKind `json:"kind"`
	Locale string              `json:"locale,omitempty"`
	Source reference.Source    `json:"source"`
	Weight int16               `json:"weight"`
}

type referenceEntryJSON struct {
	ID          ids.UUID             `json:"id"`
	Dictionary  string               `json:"dictionary"`
	Canonical   string               `json:"canonical"`
	Key         string               `json:"key"`
	Status      reference.Status     `json:"status"`
	MergedInto  ids.UUID             `json:"mergedInto,omitempty"`
	Source      reference.Source     `json:"source"`
	Occurrences int64                `json:"occurrences"`
	Revision    int64                `json:"revision"`
	Metadata    json.RawMessage      `json:"metadata"`
	Aliases     []referenceAliasJSON `json:"aliases"`
	CreatedAt   time.Time            `json:"createdAt"`
	UpdatedAt   time.Time            `json:"updatedAt"`
}

type aliasRequest struct {
	Text   string              `json:"text"`
	Kind   reference.AliasKind `json:"kind,omitempty"`
	Locale string              `json:"locale,omitempty"`
	Weight int16               `json:"weight,omitempty"`
	Reason string              `json:"reason,omitempty"`
}

type createEntryRequest struct {
	Canonical string           `json:"canonical"`
	Status    reference.Status `json:"status,omitempty"`
	Source    reference.Source `json:"source,omitempty"`
	Aliases   []aliasRequest   `json:"aliases,omitempty"`
	Metadata  json.RawMessage  `json:"metadata,omitempty"`
	Reason    string           `json:"reason,omitempty"`
}

type updateEntryRequest struct {
	Canonical *string           `json:"canonical,omitempty"`
	Status    *reference.Status `json:"status,omitempty"`
	Metadata  json.RawMessage   `json:"metadata,omitempty"`
	Reason    string            `json:"reason,omitempty"`
}

type mergeRequest struct {
	Into   ids.UUID `json:"into"`
	Reason string   `json:"reason,omitempty"`
}

type entryResponse struct {
	SchemaVersion int                 `json:"schemaVersion"`
	Revision      int64               `json:"revision"`
	Created       *bool               `json:"created,omitempty"`
	Changed       *bool               `json:"changed,omitempty"`
	Entry         referenceEntryJSON  `json:"entry"`
	Resolved      *referenceEntryJSON `json:"resolved,omitempty"`
	Alias         *referenceAliasJSON `json:"alias,omitempty"`
}

type entriesResponse struct {
	SchemaVersion int                  `json:"schemaVersion"`
	Revision      int64                `json:"revision"`
	Total         int                  `json:"total"`
	Entries       []referenceEntryJSON `json:"entries"`
}
