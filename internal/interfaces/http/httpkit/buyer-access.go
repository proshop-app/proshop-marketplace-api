package httpkit

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// SessionCookie называет защищённую cookie доступа покупателя.
const SessionCookie = "__Host-mp_access"

// BuyerGuard проверяет вход покупателя и происхождение запроса на изменение.
func BuyerGuard(
	current func(context.Context, string) (ids.UUID, error), next http.HandlerFunc,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !AllowBuyerMutation(w, r) {
			return
		}

		id, err := current(r.Context(), SessionToken(r))
		if err != nil {
			WriteError(w, r, err)
			return
		}
		next(w, WithBuyer(r, id))
	}
}

// SessionToken читает токен покупателя из cookie или заголовка запроса.
func SessionToken(r *http.Request) string {
	if cookie, err := r.Cookie(SessionCookie); err == nil && cookie.Value != "" {
		return cookie.Value
	}

	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")

	return strings.TrimSpace(token)
}

// AllowBuyerMutation проверяет происхождение запроса на изменение.
func AllowBuyerMutation(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		WriteError(w, r, ErrForbidden)

		return false
	}

	if origin := r.Header.Get("Origin"); origin != "" {
		parsed, err := url.Parse(origin)
		// Прямые browser-запросы принимаются только с собственного HTTPS origin.
		// SSR проверяет origin на своей границе, backend получает запрос без него.
		if err != nil || parsed.Scheme != "https" || parsed.Host != r.Host || parsed.Path != "" ||
			parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			WriteError(w, r, ErrForbidden)

			return false
		}
	}

	return true
}
