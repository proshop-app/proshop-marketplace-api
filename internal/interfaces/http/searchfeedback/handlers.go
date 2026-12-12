package searchfeedback

import (
	"net/http"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// BuyerKey использует только access. Выделенный бюджет оставляет время на саму выдачу.
func (h *Handlers) BuyerKey(r *http.Request) string {
	token := httpkit.SessionToken(r)
	if token == "" || h.auth == nil || h.keys == nil {
		return ""
	}
	budget := searchBuyerTimeout
	if deadline, ok := r.Context().Deadline(); ok {
		budget = min(budget, time.Until(deadline)/4)
	}
	if budget <= 0 {
		return ""
	}
	return h.keys.FromAccess(r.Context(), h.auth, token, budget)
}

func (h *Handlers) record(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	event, err := readSearchFeedback(w, r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	var accepted bool
	if h.feedback != nil {
		accepted = h.feedback.Submit(r.Context(), httpkit.ClientIP(r, h.trustedProxies), event, func() string {
			return h.BuyerKey(r)
		})
	}
	httpkit.WriteJSON(w, http.StatusOK, Response{Data: accepted})
}

// FeedbackEnabled сообщает, принимает ли транспорт события поиска.
func (h *Handlers) FeedbackEnabled() bool {
	return h.feedback != nil
}
