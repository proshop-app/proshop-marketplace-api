package reference

import (
	"net/http"

	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (h *Handlers) resolve(w http.ResponseWriter, r *http.Request) {
	dictionary := r.PathValue("dict")
	var request resolveRequest
	err := httpkit.DecodeLimited(w, r, &request, maxResolveBody)
	if err == nil && request.TenantID != "" {
		// частный слой магазина — этап частных записей; формат проверяется уже сейчас
		_, err = ids.ParseTenantID(request.TenantID)
	}
	if err != nil {
		// словарь ещё не проверен: адрес не становится меткой
		h.resolves.WithLabelValues(unknownDictionary, "invalid").Inc()
		httpkit.WriteError(w, r, err)
		return
	}
	resolution, err := h.service.Resolve(r.Context(), dictionary, request.Text)
	if err != nil {
		h.countResolve(dictionary, err)
		httpkit.WriteError(w, r, err)
		return
	}
	body := resolveJSON{
		SchemaVersion: appreference.SchemaVersion,
		Dictionary:    resolution.Dictionary,
		Revision:      resolution.Revision,
		Normalizer:    resolution.Normalizer,
		Key:           resolution.Key,
		Candidates:    make([]matchJSON, 0, len(resolution.Candidates)),
	}
	result := "miss"
	if resolution.Match != nil {
		match := matchOf(*resolution.Match)
		body.Match, result = &match, "match"
	}
	for _, candidate := range resolution.Candidates {
		body.Candidates = append(body.Candidates, matchOf(candidate))
	}
	if body.Match == nil && len(body.Candidates) > 0 {
		result = "candidates"
	}
	h.resolves.WithLabelValues(dictionary, result).Inc()
	httpkit.WriteJSON(w, http.StatusOK, body)
}

// countResolve — отказ resolve по классу ошибки. Метка словаря ставится,
// только когда сценарий уже нашёл словарь (invalid и conflict); иначе адрес
// стал бы меткой и раздул кардинальность метрики.
func (h *Handlers) countResolve(dictionary string, err error) {
	switch errs.CodeOf(err) {
	case errs.Invalid:
		h.resolves.WithLabelValues(dictionary, "invalid").Inc()
	case errs.Conflict:
		h.resolves.WithLabelValues(dictionary, "error").Inc()
	case errs.NotFound:
		h.resolves.WithLabelValues(unknownDictionary, "invalid").Inc()
	default:
		h.resolves.WithLabelValues(unknownDictionary, "error").Inc()
	}
}
