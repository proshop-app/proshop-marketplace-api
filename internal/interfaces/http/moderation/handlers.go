package moderation

import (
	"errors"
	"net/http"
	"strings"

	appmoderation "github.com/proshop-app/proshop-marketplace/internal/application/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	moderationquery "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/moderation/query"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (h *Handlers) cases(w http.ResponseWriter, r *http.Request) {
	f, err := moderationquery.Filter(r, false)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.service.ListCases(r.Context(), f)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := make([]moderationCaseJSON, 0, len(page.Items))
	for _, c := range page.Items {
		items = append(items, caseJSON(c))
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"items":  items,
		"total":  page.Total,
		"limit":  page.Limit,
		"offset": page.Offset,
	})
}

func (h *Handlers) verdicts(w http.ResponseWriter, r *http.Request) {
	f, err := moderationquery.Filter(r, true)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.service.ListVerdicts(r.Context(), f)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := make([]any, 0, len(page.Items))
	for _, v := range page.Items {
		items = append(items, verdictJSON(&v))
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"items":  items,
		"total":  page.Total,
		"limit":  page.Limit,
		"offset": page.Offset,
	})
}

func (h *Handlers) getCase(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseUUID(r.PathValue("caseId"))
	if err != nil {
		writeError(w, r, moderation.ErrInvalid)
		return
	}
	view, err := h.service.CaseDetails(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"case":     caseJSON(view.Case),
		"offer":    moderationOfferResponse(view.Offer),
		"decision": decisionJSON(view.Decision),
		"history":  decisionHistory(view.History),
	})
}

func (h *Handlers) open(w http.ResponseWriter, r *http.Request) {
	var body moderationRequest
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	id, err := ids.ParseOfferID(body.OfferID)
	if err != nil {
		writeError(w, r, moderation.ErrInvalid)
		return
	}
	principal := httpkit.Principal(r)
	actor := moderation.Actor{ID: principal.ID, Name: principal.Name}
	c, err := h.service.OpenCase(r.Context(), id, body.Note, actor)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusCreated, caseJSON(c))
}

func (h *Handlers) decide(w http.ResponseWriter, r *http.Request) {
	var body moderationRequest
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	if body.ExpectedVersion < 1 {
		writeError(w, r, moderation.ErrInvalid)
		return
	}
	id, err := ids.ParseUUID(r.PathValue("caseId"))
	if err != nil {
		writeError(w, r, moderation.ErrInvalid)
		return
	}
	principal := httpkit.Principal(r)
	cmd := appmoderation.DecisionCommand{
		CaseID:          id,
		ExpectedVersion: body.ExpectedVersion,
		Reason:          body.Reason,
		Note:            body.Note,
		Operator:        moderation.Actor{ID: principal.ID, Name: principal.Name},
		IdempotencyKey:  r.Header.Get("Idempotency-Key"),
	}
	decide := h.service.Allow
	if strings.HasSuffix(r.URL.Path, "/reject") {
		decide = h.service.Reject
	}
	c, err := decide(r.Context(), cmd)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, caseJSON(c))
}

func (h *Handlers) offer(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseOfferID(r.PathValue("offerId"))
	if err != nil {
		writeError(w, r, moderation.ErrInvalid)
		return
	}
	view, err := h.service.GetOffer(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var c *moderationCaseJSON
	if view.Case != nil {
		value := caseJSON(*view.Case)
		c = &value
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"offer":       moderationOfferResponse(view.Offer),
		"participant": view.Participant,
		"verdicts":    verdictHistory(view.Verdicts),
		"verdict":     verdictJSON(view.Verdict),
		"case":        c,
		"history":     decisionHistory(view.History),
	})
}

func (h *Handlers) phrases(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.ListStopPhrases(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	if items == nil {
		items = []moderation.StopPhrase{}
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handlers) addPhrase(w http.ResponseWriter, r *http.Request) {
	var body moderationRequest
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	principal := httpkit.Principal(r)
	actor := moderation.Actor{ID: principal.ID, Name: principal.Name}
	phrase, err := h.service.CreateStopPhrase(r.Context(), body.Text, actor)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusCreated, phrase)
}

func (h *Handlers) removePhrase(w http.ResponseWriter, r *http.Request) {
	if err := h.service.RemoveStopPhrase(r.Context(), r.PathValue("key")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) reasons(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.ListReasons(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	if items == nil {
		items = []moderation.ReasonCode{}
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handlers) putReason(w http.ResponseWriter, r *http.Request) {
	var body moderationRequest
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	reason := moderation.ReasonCode{Code: r.PathValue("code"), Text: body.Message}
	if err := h.service.PutReason(r.Context(), reason); err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, reason)
}

func (h *Handlers) addReason(w http.ResponseWriter, r *http.Request) {
	var body moderationRequest
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	reason := moderation.ReasonCode{Code: body.Code, Text: body.Message}
	if err := h.service.AddReason(r.Context(), reason); err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusCreated, reason)
}

func (h *Handlers) rules(w http.ResponseWriter, r *http.Request) {
	view, err := h.service.Rules(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, view)
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	httpkit.WriteErrorWith(w, r, err, func(err error, body *httpkit.ErrorBody) {
		var conflict *moderation.CaseConflict
		if errors.As(err, &conflict) {
			body.Case = caseJSON(conflict.Current)
		}
	})
}
