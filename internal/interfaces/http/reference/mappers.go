package reference

import (
	"net/http"
	"strconv"

	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
)

func matchOf(match appreference.Match) matchJSON {
	return matchJSON{
		EntryID:    match.EntryID,
		Canonical:  match.Canonical,
		AliasKey:   match.AliasKey,
		Status:     match.Status,
		Scope:      scopeGlobal,
		Confidence: match.Confidence,
		Weight:     match.Weight,
	}
}

func dictionaryRevisionOf(r *http.Request) (int64, error) {
	values := r.Header.Values("If-Match")
	if len(values) != 1 {
		return 0, ErrIfMatchRequired.WithMessage("нужен один If-Match с головой словаря: reference-N в кавычках")
	}
	raw := values[0]
	if len(raw) < len(`"reference-0"`) {
		return 0, ErrIfMatchRequired
	}
	revision, err := strconv.ParseInt(raw[len(`"reference-`):len(raw)-1], 10, 64)
	if err != nil || revision < 0 || raw != dictionaryRevisionETag(revision) {
		return 0, ErrIfMatchRequired.WithMessage("If-Match — reference-N в кавычках из списка записей")
	}
	return revision, nil
}
