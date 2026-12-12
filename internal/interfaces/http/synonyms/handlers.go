package synonyms

import (
	"net/http"
	"strconv"

	"github.com/proshop-app/proshop-marketplace/internal/domain/synonyms"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const synonymCommandsBody = 256 << 10

func (h Handlers) snapshot(w http.ResponseWriter, r *http.Request) {
	etag := r.Header.Get("If-None-Match")
	rev, body, err := h.service.Snapshot(r.Context(), synonymRevision(etag))
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	current := synonymETag(rev)
	w.Header().Set("ETag", current)
	w.Header().Set("Cache-Control", "private, no-cache")
	if httpkit.ETagMatches(etag, current) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (h Handlers) list(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit := 50
	if raw := query.Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			httpkit.WriteError(w, r, synonyms.ErrInvalid)
			return
		}
		limit = parsed
	}
	result, err := h.service.List(r.Context(), query.Get("after"), limit)
	writeSynonymResult(w, r, result, err)
}

func (h Handlers) disable(w http.ResponseWriter, r *http.Request) {
	var data synonymDisable
	if err := httpkit.DecodeLimited(w, r, &data, synonymCommandsBody); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	if data.Enabled == nil || *data.Enabled || data.ExpectedRevision == nil {
		httpkit.WriteError(w, r, synonyms.ErrInvalid)
		return
	}
	rev, err := h.service.Disable(r.Context(), r.PathValue("id"), data.command(r))
	writeSynonymResult(w, r, map[string]int64{"revision": rev}, err)
}

func (h Handlers) stopList(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.StopList(r.Context())
	writeSynonymResult(w, r, result, err)
}

func (h Handlers) replaceStopList(w http.ResponseWriter, r *http.Request) {
	var data synonymStopList
	if err := httpkit.DecodeLimited(w, r, &data, synonymCommandsBody); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	if data.ExpectedRevision == nil {
		httpkit.WriteError(w, r, synonyms.ErrInvalid)
		return
	}
	result, err := h.service.ReplaceStopList(r.Context(), data.BlockedTerms, data.command(r))
	writeSynonymResult(w, r, result, err)
}
