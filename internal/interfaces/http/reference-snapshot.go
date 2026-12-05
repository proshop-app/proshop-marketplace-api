package http

import (
	"log/slog"
	"net/http"
	"strconv"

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

func (h *referenceHandlers) snapshot(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if scope := query.Get("scope"); scope != "" && scope != scopeGlobal {
		writeError(w, r, ErrScopeUnsupported)
		return
	}
	var since *int64
	if raw := query.Get("since"); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 0 {
			writeError(w, r, ErrInvalidQuery.WithMessage("since — неотрицательная ревизия"))
			return
		}
		since = &value
	}
	snapshot, err := h.service.SnapshotView(r.Context(), r.PathValue("dict"), since, query.Get("cursor"))
	if err != nil {
		writeError(w, r, err)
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
		// Написания объединённого бренда теперь принадлежат выжившей записи.
		if snapshot.Dictionary == reference.BrandDictionary && entry.Status == reference.StatusMerged {
			body.Removed = append(body.Removed, entry.ID)
			continue
		}
		item := snapshotEntryJSON{
			ID:         entry.ID,
			Canonical:  entry.CanonicalName,
			Key:        entry.CanonicalKey,
			Status:     entry.Status,
			MergedInto: entry.MergedInto,
			Aliases:    make([]snapshotAliasJSON, 0, len(entry.Aliases)),
		}
		item.Directions, item.Order, item.Label, item.Meta = entry.Directions, entry.Order, entry.Label, entry.Meta
		if entry.MetadataError != nil {
			loggerFrom(r.Context()).WarnContext(
				r.Context(),
				"не удалось прочитать метаданные записи справочника",
				slog.String("entryId", string(entry.ID)),
				slog.Any("error", entry.MetadataError),
			)
		}
		for _, alias := range entry.Aliases {
			item.Aliases = append(item.Aliases, snapshotAliasJSON{Text: alias.Text, Key: alias.Key, Kind: alias.Kind})
		}
		body.Entries = append(body.Entries, item)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, body)
}
