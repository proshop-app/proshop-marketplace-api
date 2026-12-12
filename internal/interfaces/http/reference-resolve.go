package http

import (
	"errors"
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	"github.com/prometheus/client_golang/prometheus"

	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type resolveRequest struct {
	Text     string `json:"text"`
	TenantID string `json:"tenantId,omitempty"`
}

type matchJSON struct {
	EntryID    ids.UUID         `json:"entryId"`
	Canonical  string           `json:"canonical"`
	AliasKey   string           `json:"aliasKey"`
	Status     reference.Status `json:"status"`
	Scope      string           `json:"scope"`
	Confidence string           `json:"confidence,omitempty"`
	Weight     float64          `json:"weight"`
}

type resolveJSON struct {
	SchemaVersion int         `json:"schemaVersion"`
	Dictionary    string      `json:"dictionary"`
	Revision      int64       `json:"revision"`
	Normalizer    string      `json:"normalizer"`
	Key           string      `json:"key"`
	Match         *matchJSON  `json:"match,omitempty"`
	Candidates    []matchJSON `json:"candidates"`
}

func newReferenceHandlers(service *appreference.Service, registerer prometheus.Registerer) *referenceHandlers {
	h := &referenceHandlers{
		service: service,
		resolves: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "marketplace_reference_resolve_total",
				Help: "Разрешения написаний реестра: match, candidates, miss, invalid, error.",
			},
			[]string{"dictionary", "result"},
		),
	}
	if registerer == nil {
		return h
	}
	// маршруты собираются не один раз на реестр метрик: счётчик берётся уже заведённый
	var already prometheus.AlreadyRegisteredError
	switch err := registerer.Register(h.resolves); {
	case errors.As(err, &already):
		if existing, ok := already.ExistingCollector.(*prometheus.CounterVec); ok {
			h.resolves = existing
		}
	case err != nil:
		panic(err)
	}
	return h
}

func (h *referenceHandlers) resolve(w http.ResponseWriter, r *http.Request) {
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
		writeError(w, r, err)
		return
	}
	resolution, err := h.service.Resolve(r.Context(), dictionary, request.Text)
	if err != nil {
		h.countResolve(dictionary, err)
		writeError(w, r, err)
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
func (h *referenceHandlers) countResolve(dictionary string, err error) {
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
