package reference

import (
	"net/http"

	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func metaOf(r *http.Request, source reference.Source, reason string) reference.Meta {
	return reference.Meta{Actor: httpkit.Principal(r).ID, Source: source, Reason: reason}
}

func specOf(request aliasRequest) appreference.AliasSpec {
	return appreference.AliasSpec{
		Text:   request.Text,
		Kind:   request.Kind,
		Locale: request.Locale,
		Weight: request.Weight,
	}
}

func entryOf(state reference.EntryState) referenceEntryJSON {
	entry := referenceEntryJSON{
		ID:          state.ID,
		Dictionary:  state.Dictionary,
		Canonical:   state.CanonicalName,
		Key:         state.CanonicalKey,
		Status:      state.Status,
		MergedInto:  state.MergedInto,
		Source:      state.Source,
		Occurrences: state.Occurrences,
		Revision:    state.Revision,
		Metadata:    state.Metadata,
		Aliases:     make([]referenceAliasJSON, 0, len(state.Aliases)),
		CreatedAt:   state.CreatedAt,
		UpdatedAt:   state.UpdatedAt,
	}
	for _, alias := range state.Aliases {
		entry.Aliases = append(entry.Aliases, aliasOf(alias))
	}
	return entry
}

func aliasOf(alias reference.AliasState) referenceAliasJSON {
	return referenceAliasJSON{
		ID:     alias.ID,
		Text:   alias.Text,
		Key:    alias.Key,
		Kind:   alias.Kind,
		Locale: alias.Locale,
		Source: alias.Source,
		Weight: alias.Weight,
	}
}
