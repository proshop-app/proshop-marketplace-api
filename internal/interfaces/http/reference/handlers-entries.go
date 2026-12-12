package reference

import (
	"net/http"

	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := reference.ListFilter{Status: reference.Status(query.Get("status"))}
	limit, offset, err := httpkit.ParsePage(r.URL.Query(), 0, false)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	filter.Limit, filter.Offset = limit, offset
	page, err := h.service.List(r.Context(), r.PathValue("dict"), filter)
	if err != nil {
		httpkit.WriteError(w, r, err)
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

func (h *Handlers) get(w http.ResponseWriter, r *http.Request) {
	view, err := h.service.Get(r.Context(), r.PathValue("dict"), ids.UUID(r.PathValue("id")))
	if err != nil {
		httpkit.WriteError(w, r, err)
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

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	var request createEntryRequest
	if err := httpkit.ReadJSON(w, r, &request); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	if request.Status == "" {
		request.Status = reference.StatusCandidate
	}
	if request.Source == "" {
		request.Source = reference.SourceOperator
	}
	if !referenceSources[request.Source] {
		httpkit.WriteError(w, r, reference.ErrInvalid.WithMessage("source — operator или catalog"))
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
		httpkit.WriteError(w, r, err)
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

func (h *Handlers) update(w http.ResponseWriter, r *http.Request) {
	ifMatch, err := revisionOf(r)
	var request updateEntryRequest
	if err == nil {
		err = httpkit.ReadJSON(w, r, &request)
	}
	if err != nil {
		httpkit.WriteError(w, r, err)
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

func (h *Handlers) merge(w http.ResponseWriter, r *http.Request) {
	ifMatch, err := revisionOf(r)
	var request mergeRequest
	if err == nil {
		err = httpkit.ReadJSON(w, r, &request)
	}
	if err != nil {
		httpkit.WriteError(w, r, err)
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

func (h *Handlers) addAlias(w http.ResponseWriter, r *http.Request) {
	var request aliasRequest
	if err := httpkit.ReadJSON(w, r, &request); err != nil {
		httpkit.WriteError(w, r, err)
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

func (h *Handlers) removeAlias(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.RemoveAlias(r.Context(), appreference.RemoveAliasCommand{
		Dictionary: r.PathValue("dict"),
		AliasID:    ids.UUID(r.PathValue("id")),
		Meta:       metaOf(r, reference.SourceOperator, r.URL.Query().Get("reason")),
	})
	h.writeChanged(w, r, result, err, http.StatusOK)
}

func (h *Handlers) writeChanged(
	w http.ResponseWriter,
	r *http.Request,
	result appreference.EntryResult,
	err error,
	status int,
) {
	if err != nil {
		httpkit.WriteError(w, r, err)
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
