package reference

import (
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type snapshotAliasJSON struct {
	Text string              `json:"text"`
	Key  string              `json:"key"`
	Kind reference.AliasKind `json:"kind"`
}

type snapshotEntryJSON struct {
	Meta       *taxonomy.ValueMeta `json:"meta,omitempty"`
	Directions []string            `json:"directions"`
	Order      int                 `json:"order"`
	Label      string              `json:"label,omitempty"`
	ID         ids.UUID            `json:"id"`
	Canonical  string              `json:"canonical"`
	Key        string              `json:"key"`
	Status     reference.Status    `json:"status"`
	MergedInto ids.UUID            `json:"mergedInto,omitempty"`
	Aliases    []snapshotAliasJSON `json:"aliases"`
}

type discoveryJSON struct {
	SchemaVersion int                           `json:"schemaVersion"`
	Dictionaries  []appreference.DictionaryView `json:"dictionaries"`
}

type snapshotJSON struct {
	NextCursor    string              `json:"nextCursor,omitempty"`
	Kind          reference.Kind      `json:"kind"`
	SchemaVersion int                 `json:"schemaVersion"`
	Dictionary    string              `json:"dictionary"`
	Revision      int64               `json:"revision"`
	Normalizer    string              `json:"normalizer"`
	Full          bool                `json:"full"`
	Entries       []snapshotEntryJSON `json:"entries"`
	Removed       []ids.UUID          `json:"removed"`
}
