package operator

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/event"
	"github.com/proshop-app/proshop-marketplace/internal/domain/identity"
	"github.com/proshop-app/proshop-marketplace/internal/domain/operator"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	// OperatorCookie называет cookie доступа оператора.
	OperatorCookie = "__Host-kvazar_operator"
	// OperatorKeyCookie называет cookie обновления сессии оператора.
	OperatorKeyCookie = "__Host-kvazar_operator_key"
)

func (h *Handlers) csrf(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Origin") != h.origin || h.origin == "" ||
		r.Header.Get("X-Requested-With") != "KvazarOperator" {
		httpkit.WriteError(w, r, operator.ErrForbidden)
		return false
	}
	return true
}

func (h *Handlers) withToken(machine string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var principal operator.Principal
		if r.Header.Get("Authorization") != "" {
			presented, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !found || machine == "" || subtle.ConstantTimeCompare([]byte(presented), []byte(machine)) != 1 {
				httpkit.WriteError(w, r, httpkit.ErrUnauthorized)
				return
			}
			principal = operator.Principal{ID: "machine", Name: "Служебный доступ", Role: operator.Role}
		} else {
			if h.auth == nil || operatorToken(r) == "" {
				httpkit.WriteError(w, r, httpkit.ErrUnauthorized)
				return
			}
			var err error
			principal, err = h.auth.Current(r.Context(), operatorToken(r))
			if err != nil {
				httpkit.WriteError(w, r, err)
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead && !h.csrf(w, r) {
				return
			}
		}
		if err := operator.Require(principal); err != nil {
			httpkit.WriteError(w, r, err)
			return
		}
		next(w, httpkit.WithPrincipal(r, principal))
	}
}

// Live проверяет именную операторскую сессию.
func (h *Handlers) Live(next http.HandlerFunc) http.HandlerFunc {
	return h.withToken("", func(w http.ResponseWriter, r *http.Request) {
		if err := h.auth.RequireLive(r.Context(), operatorKey(r)); err != nil {
			httpkit.WriteError(w, r, err)
			return
		}
		next(w, r)
	})
}

func (h *Handlers) session(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.profileAllowed(w, r) {
		return
	}

	if h.auth == nil {
		httpkit.WriteError(w, r, operator.ErrUnauthorized)
		return
	}

	principal, access, err := h.auth.Profile(r.Context(), operatorToken(r), operatorKey(r))
	if err != nil {
		if errors.Is(err, identity.ErrRefreshRejected) {
			clearOperatorCookies(w)
		}
		httpkit.WriteError(w, r, err)

		return
	}

	if access.Key != "" {
		setOperatorCookies(w, access)
	}

	httpkit.WriteJSON(w, http.StatusOK, operatorProfileJSON{
		Principal: principal,
		Exp:       access.AccessExpiresAt.Unix(),
	})
}

func (h *Handlers) refresh(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.csrf(w, r) {
		return
	}

	if h.auth == nil {
		httpkit.WriteError(w, r, operator.ErrUnauthorized)
		return
	}

	principal, access, err := h.auth.Refresh(r.Context(), operatorKey(r))
	if err != nil {
		if errors.Is(err, identity.ErrRefreshRejected) {
			clearOperatorCookies(w)
		}
		httpkit.WriteError(w, r, err)

		return
	}

	setOperatorCookies(w, access)
	httpkit.WriteJSON(w, http.StatusOK, operatorProfileJSON{
		Principal: principal,
		Exp:       access.AccessExpiresAt.Unix(),
	})
}

func (h *Handlers) login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.csrf(w, r) {
		return
	}
	if h.auth == nil {
		httpkit.WriteError(w, r, operator.ErrUnauthorized)
		return
	}
	var body loginOperatorJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	principal, access, err := h.auth.Login(
		r.Context(),
		body.Email,
		body.Password,
		httpkit.ClientIP(r, h.trustedProxies),
		operatorKey(r),
	)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	setOperatorCookies(w, access)
	httpkit.WriteJSON(w, http.StatusOK, operatorProfileJSON{
		Principal: principal,
		Exp:       access.AccessExpiresAt.Unix(),
	})
}

func (h *Handlers) logout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.csrf(w, r) {
		return
	}
	if h.auth != nil {
		if err := h.auth.Logout(r.Context(), operatorKey(r)); err != nil {
			httpkit.WriteError(w, r, err)
			return
		}
	}

	clearOperatorCookies(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) listEvents(w http.ResponseWriter, r *http.Request) {
	f := ports.EventFilter{
		TenantID: r.URL.Query().Get("tenantId"),
		Status:   r.URL.Query().Get("status"),
		Topic:    r.URL.Query().Get("type"),
		Reason:   r.URL.Query().Get("reason"),
	}
	limit, offset, err := httpkit.ParsePage(r.URL.Query(), 0, false)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	f.Limit, f.Offset = limit, offset
	page, err := h.events.List(r.Context(), httpkit.Principal(r), f)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	body := eventListJSON{Items: []parkedEventJSON{}, Total: page.Total, Limit: page.Limit, Offset: page.Offset}
	for _, item := range page.Items {
		body.Items = append(body.Items, eventJSON(item))
	}
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, http.StatusOK, body)
}

func (h *Handlers) retry(w http.ResponseWriter, r *http.Request) { h.decide(w, r, true) }

func (h *Handlers) resolve(w http.ResponseWriter, r *http.Request) { h.decide(w, r, false) }

func (h *Handlers) decide(w http.ResponseWriter, r *http.Request, retry bool) {
	id, err := strconv.ParseInt(r.PathValue("eventId"), 10, 64)
	if err != nil || id <= 0 {
		httpkit.WriteError(w, r, httpkit.ErrInvalidQuery)
		return
	}
	var body eventNoteJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	if body.ExpectedVersion < 1 {
		httpkit.WriteError(w, r, httpkit.ErrInvalidBody)
		return
	}
	result, err := h.events.DecideWithKey(
		r.Context(),
		httpkit.Principal(r),
		id,
		body.ExpectedVersion,
		retry,
		body.Note,
		r.Header.Get("Idempotency-Key"),
	)
	if errors.Is(err, event.ErrConflict) {
		current := eventJSON(result)
		writeErrorWithEvent(w, r, err, &current)
		return
	}
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, http.StatusOK, eventJSON(result))
}

// Only проверяет роль оператора или служебный токен.
func (h *Handlers) Only(next http.HandlerFunc) http.HandlerFunc {
	return h.withToken(h.token, next)
}

func writeErrorWithEvent(w http.ResponseWriter, r *http.Request, err error, event *parkedEventJSON) {
	httpkit.WriteErrorWith(w, r, err, func(_ error, body *httpkit.ErrorBody) { body.Event = event })
}
