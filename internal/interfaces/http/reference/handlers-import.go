package reference

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func (h *Handlers) summaries(w http.ResponseWriter, r *http.Request) {
	dictionaries, err := h.service.DictionarySummaries(r.Context())
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, http.StatusOK, referenceSummariesResponse{SchemaVersion: 1, Dictionaries: dictionaries})
}

func (h *Handlers) importPackage(w http.ResponseWriter, r *http.Request) {
	input, err := decodeReferenceImport(w, r)
	if err != nil {
		writeReferenceImportError(w, r, err)
		return
	}
	if err := r.Context().Err(); err != nil {
		writeReferenceImportError(w, r, err)
		return
	}
	results, err := h.service.Import(r.Context(), httpkit.Principal(r).ID, input)
	if err != nil {
		writeReferenceImportError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, http.StatusOK, referenceImportResponse{SchemaVersion: 1, Dictionaries: results})
}
