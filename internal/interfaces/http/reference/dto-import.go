package reference

import (
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
)

type referenceImportResponse struct {
	SchemaVersion int                         `json:"schemaVersion"`
	Dictionaries  []appreference.ImportResult `json:"dictionaries"`
}

type referenceSummariesResponse struct {
	SchemaVersion int                              `json:"schemaVersion"`
	Dictionaries  []appreference.DictionarySummary `json:"dictionaries"`
}
