package buyer

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/domain/identity"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// start — начать вход: POST /api/v1/auth/call {phone}.
func (h *Handlers) start(w http.ResponseWriter, r *http.Request) {
	if !httpkit.AllowBuyerMutation(w, r) {
		return
	}
	var body startLoginJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	view, err := h.auth.StartLogin(r.Context(), body.Phone, httpkit.ClientIP(r, h.trustedProxies))
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	httpkit.WriteJSON(w, http.StatusCreated, challengeOf(view))
}

// check — состояние проверки; подтверждённый звонок выдаёт сессию в куке.
func (h *Handlers) check(w http.ResponseWriter, r *http.Request) {
	if !httpkit.AllowBuyerMutation(w, r) {
		return
	}
	var body checkLoginJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	challengeID, err := ids.ParseUUID(body.ChallengeID)
	if err != nil {
		httpkit.WriteError(w, r, buyer.ErrChallengeNotFound)

		return
	}

	result, err := h.auth.CheckLogin(r.Context(), challengeID)
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	out := loginJSON{challengeJSON: challengeOf(result.Challenge)}

	if session := result.Session; session != nil {
		setBuyerCookies(w, *session)

		// для клиента вход состоялся: внутреннее «проверка использована» наружу не выходит
		expires := session.AccessExpiresAt.UTC()
		out.Status = string(buyer.ChallengeConfirmed)
		out.Buyer = buyerOf(*session)
		out.SessionExpiresAt = &expires
	}

	httpkit.WriteJSON(w, http.StatusOK, out)
}

// logout закрывает только refresh; JWT остаётся действителен до exp.
func (h *Handlers) logout(w http.ResponseWriter, r *http.Request) {
	if !httpkit.AllowBuyerMutation(w, r) {
		return
	}

	err := h.auth.Logout(r.Context(), refreshKey(r))
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	ClearBuyerCookies(w)
	w.WriteHeader(http.StatusNoContent)
}

// refresh доступен только по отдельному HttpOnly ключу, не по access JWT.
func (h *Handlers) refresh(w http.ResponseWriter, r *http.Request) {
	if !httpkit.AllowBuyerMutation(w, r) {
		return
	}

	session, err := h.auth.Refresh(r.Context(), refreshKey(r))
	if err != nil {
		if errors.Is(err, identity.ErrRefreshRejected) {
			ClearBuyerCookies(w)
		}
		httpkit.WriteError(w, r, err)

		return
	}

	setBuyerCookies(w, session)
	httpkit.WriteJSON(w, http.StatusOK, buyerOf(session))
}

// me — единственная GET-ручка, допускающая silent refresh при загрузке.
func (h *Handlers) me(w http.ResponseWriter, r *http.Request) {
	// Не разрешаем cross-site загрузкой вращать cookie через GET.
	if !httpkit.AllowBuyerMutation(w, r) {
		return
	}

	session, err := h.auth.Bootstrap(r.Context(), httpkit.SessionToken(r), refreshKey(r))
	if err != nil {
		if errors.Is(err, identity.ErrRefreshRejected) {
			ClearBuyerCookies(w)
		}
		httpkit.WriteError(w, r, err)

		return
	}

	if session.Key != "" {
		setBuyerCookies(w, session)
	}

	httpkit.WriteJSON(w, http.StatusOK, buyerOf(session))
}

// smsruWebhook — оповещение sms.ru: форма с записями data[N] вида
// «callcheck_status\n<check_id>\n<код>\n<время>». Телу не верим: состояние
// перечитывается у шлюза. Ответ «100» — иначе шлюз повторяет доставку.
func (h *Handlers) smsruWebhook(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, httpkit.MaxBodyBytes)
	if err := r.ParseForm(); err != nil {
		httpkit.WriteError(w, r, httpkit.ErrInvalidBody.Wrap(err))

		return
	}

	for key, values := range r.PostForm {
		if !strings.HasPrefix(key, "data[") {
			continue
		}

		for _, entry := range values {
			lines := strings.Split(strings.ReplaceAll(entry, "\r", ""), "\n")
			if len(lines) < 2 || strings.TrimSpace(lines[0]) != "callcheck_status" ||
				strings.TrimSpace(lines[1]) == "" {
				continue
			}

			if err := h.auth.RefreshByProvider(r.Context(), strings.TrimSpace(lines[1])); err != nil {
				httpkit.LoggerFrom(r.Context()).Warn("sms.ru: оповещение не обработано", slog.Any("error", err))
			}
		}
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(smsruAck))
}
