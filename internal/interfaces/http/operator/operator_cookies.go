package operator

import (
	"net/http"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

func operatorKey(r *http.Request) string {
	cookie, err := r.Cookie(OperatorKeyCookie)
	if err != nil {
		return ""
	}

	return cookie.Value
}

func setOperatorCookies(w http.ResponseWriter, access ports.IdentityAccess) {
	age := max(1, int(time.Until(access.ExpiresAt).Seconds()))
	setOperatorCookie(w, OperatorCookie, access.Token, age)
	setOperatorCookie(w, OperatorKeyCookie, access.Key, age)
}

func setOperatorCookie(w http.ResponseWriter, name, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    token,
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   maxAge,
	})
}

func clearOperatorCookies(w http.ResponseWriter) {
	for _, name := range []string{OperatorCookie, OperatorKeyCookie} {
		setOperatorCookie(w, name, "", -1)
	}
}

func operatorToken(r *http.Request) string {
	cookie, err := r.Cookie(OperatorCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}
