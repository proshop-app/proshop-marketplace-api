package http

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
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

func (h *referenceHandlers) list(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := reference.ListFilter{Status: reference.Status(query.Get("status"))}
	limit, offset, err := httpkit.ParsePage(r.URL.Query(), 0, false)
	if err != nil {
		writeError(w, r, err)
		return
	}
	filter.Limit, filter.Offset = limit, offset
	page, err := h.service.List(r.Context(), r.PathValue("dict"), filter)
	if err != nil {
		writeError(w, r, err)
		return
	}
	body := entriesResponse{
		SchemaVersion: appreference.SchemaVersion,
		Revision:      page.Revision,
		Total:         page.Total,
		Entries:       make([]referenceEntryJSON, 0, len(page.Entries)),
	}
	for _, entry := range page.Entries {
		body.Entries = append(body.Entries, entryOf(entry))
	}
	w.Header().Set("ETag", dictionaryRevisionETag(page.Revision))
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, http.StatusOK, body)
}

func (h *referenceHandlers) get(w http.ResponseWriter, r *http.Request) {
	view, err := h.service.Get(r.Context(), r.PathValue("dict"), ids.UUID(r.PathValue("id")))
	if err != nil {
		writeError(w, r, err)
		return
	}
	body := entryResponse{
		SchemaVersion: appreference.SchemaVersion,
		Revision:      view.Revision,
		Entry:         entryOf(view.Entry),
	}
	if view.Resolved != nil {
		resolved := entryOf(*view.Resolved)
		body.Resolved = &resolved
	}
	writeEntry(w, http.StatusOK, body)
}

func (h *referenceHandlers) create(w http.ResponseWriter, r *http.Request) {
	var request createEntryRequest
	if err := httpkit.ReadJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if request.Status == "" {
		request.Status = reference.StatusCandidate
	}
	if request.Source == "" {
		request.Source = reference.SourceOperator
	}
	if !referenceSources[request.Source] {
		writeError(w, r, reference.ErrInvalid.WithMessage("source — operator или catalog"))
		return
	}
	specs := make([]appreference.AliasSpec, 0, len(request.Aliases))
	for _, alias := range request.Aliases {
		specs = append(specs, specOf(alias))
	}
	result, err := h.service.Create(r.Context(), appreference.CreateCommand{
		Dictionary: r.PathValue("dict"),
		Name:       request.Canonical,
		Status:     request.Status,
		Aliases:    specs,
		Metadata:   request.Metadata,
		Meta:       metaOf(r, request.Source, request.Reason),
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusOK
	if result.Created {
		status = http.StatusCreated
	}
	created := result.Created
	writeEntry(w, status, entryResponse{
		SchemaVersion: appreference.SchemaVersion,
		Revision:      result.Revision,
		Created:       &created,
		Entry:         entryOf(result.Entry),
	})
}

func (h *referenceHandlers) update(w http.ResponseWriter, r *http.Request) {
	ifMatch, err := revisionOf(r)
	var request updateEntryRequest
	if err == nil {
		err = httpkit.ReadJSON(w, r, &request)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.service.Update(r.Context(), appreference.UpdateCommand{
		Dictionary: r.PathValue("dict"),
		ID:         ids.UUID(r.PathValue("id")),
		IfMatch:    ifMatch,
		Name:       request.Canonical,
		Status:     request.Status,
		Metadata:   request.Metadata,
		Meta:       metaOf(r, reference.SourceOperator, request.Reason),
	})
	h.writeChanged(w, r, result, err, http.StatusOK)
}

func (h *referenceHandlers) merge(w http.ResponseWriter, r *http.Request) {
	ifMatch, err := revisionOf(r)
	var request mergeRequest
	if err == nil {
		err = httpkit.ReadJSON(w, r, &request)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.service.Merge(r.Context(), appreference.MergeCommand{
		Dictionary: r.PathValue("dict"),
		ID:         ids.UUID(r.PathValue("id")),
		Into:       request.Into,
		IfMatch:    ifMatch,
		Meta:       metaOf(r, reference.SourceOperator, request.Reason),
	})
	h.writeChanged(w, r, result, err, http.StatusOK)
}

func (h *referenceHandlers) addAlias(w http.ResponseWriter, r *http.Request) {
	var request aliasRequest
	if err := httpkit.ReadJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.service.AddAlias(r.Context(), appreference.AddAliasCommand{
		Dictionary: r.PathValue("dict"),
		EntryID:    ids.UUID(r.PathValue("id")),
		Alias:      specOf(request),
		Meta:       metaOf(r, reference.SourceOperator, request.Reason),
	})
	status := http.StatusOK
	if result.Changed {
		status = http.StatusCreated
	}
	h.writeChanged(w, r, result, err, status)
}

func (h *referenceHandlers) removeAlias(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.RemoveAlias(r.Context(), appreference.RemoveAliasCommand{
		Dictionary: r.PathValue("dict"),
		AliasID:    ids.UUID(r.PathValue("id")),
		Meta:       metaOf(r, reference.SourceOperator, r.URL.Query().Get("reason")),
	})
	h.writeChanged(w, r, result, err, http.StatusOK)
}

func (h *referenceHandlers) writeChanged(
	w http.ResponseWriter,
	r *http.Request,
	result appreference.EntryResult,
	err error,
	status int,
) {
	if err != nil {
		writeError(w, r, err)
		return
	}
	changed := result.Changed
	body := entryResponse{
		SchemaVersion: appreference.SchemaVersion,
		Revision:      result.Revision,
		Changed:       &changed,
		Entry:         entryOf(result.Entry),
	}
	if result.Alias != nil {
		alias := aliasOf(*result.Alias)
		body.Alias = &alias
	}
	writeEntry(w, status, body)
}

// writeEntry отдаёт запись с её ревизией в ETag: её клиент возвращает в If-Match.
func writeEntry(w http.ResponseWriter, status int, body entryResponse) {
	w.Header().Set("ETag", `"`+strconv.FormatInt(body.Entry.Revision, 10)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, status, body)
}

// revisionOf — ревизия записи из If-Match: "12", W/"12" или 12.
func revisionOf(r *http.Request) (int64, error) {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" {
		return 0, ErrIfMatchRequired
	}
	raw = strings.Trim(strings.TrimPrefix(raw, "W/"), `"`)
	revision, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || revision < 1 {
		return 0, ErrIfMatchRequired.WithMessage("If-Match — ревизия записи из ETag")
	}
	return revision, nil
}

func metaOf(r *http.Request, source reference.Source, reason string) reference.Meta {
	return reference.Meta{Actor: principalFrom(r).ID, Source: source, Reason: reason}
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
