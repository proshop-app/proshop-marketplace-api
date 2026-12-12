package reference

import (
	"net/http"
	"strconv"

	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func (h *Handlers) snapshot(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if scope := query.Get("scope"); scope != "" && scope != scopeGlobal {
		httpkit.WriteError(w, r, ErrScopeUnsupported)
		return
	}
	var since *int64
	if raw := query.Get("since"); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 0 {
			httpkit.WriteError(w, r, httpkit.ErrInvalidQuery.WithMessage("since — неотрицательная ревизия"))
			return
		}
		since = &value
	}
	snapshot, err := h.service.SnapshotView(r.Context(), r.PathValue("dict"), since, query.Get("cursor"))
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	body := snapshotJSON{
		Kind:          snapshot.Kind,
		SchemaVersion: appreference.SnapshotSchemaVersion,
		NextCursor:    snapshot.NextCursor,
		Dictionary:    snapshot.Dictionary,
		Revision:      snapshot.Revision,
		Normalizer:    snapshot.Normalizer,
		Full:          snapshot.Full,
		Entries:       make([]snapshotEntryJSON, 0, len(snapshot.EntryViews)),
		Removed:       snapshot.Removed,
	}
	for _, entry := range snapshot.EntryViews {
		body.Entries = append(body.Entries, snapshotEntry(r.Context(), entry))
	}
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, http.StatusOK, body)
}
