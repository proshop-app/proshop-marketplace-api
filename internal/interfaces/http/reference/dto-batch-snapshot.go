package reference

import (
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
)

type batchSnapshotHeader struct {
	SchemaVersion int                            `json:"schemaVersion"`
	Dictionaries  []appreference.BatchDictionary `json:"dictionaries"`
}

type batchSnapshotEntry struct {
	Code  string            `json:"code"`
	Entry snapshotEntryJSON `json:"entry"`
}

type batchSnapshotEnd struct {
	NextCursor string `json:"nextCursor"`
}
