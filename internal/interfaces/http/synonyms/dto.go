package synonyms

type synonymChange struct {
	ExpectedRevision *int64 `json:"expectedRevision"`
	Reason           string `json:"reason"`
}

type synonymDisable struct {
	synonymChange
	Enabled *bool `json:"enabled"`
}

type synonymStopList struct {
	synonymChange
	BlockedTerms []string `json:"blockedTerms"`
}
