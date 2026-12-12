package buyer

import (
	"net/http"
	"time"

	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func setBuyerCookies(w http.ResponseWriter, session appbuyer.IssuedSession) {
	for name, value := range map[string]string{
		httpkit.SessionCookie: session.Token,
		RefreshCookie:         session.Key,
	} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    value,
			Path:     "/",
			Expires:  session.ExpiresAt,
			MaxAge:   max(1, int(time.Until(session.ExpiresAt).Seconds())),
			Secure:   true,
			HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
		})
	}

	clearBuyerCookie(w, staleSessionCookie)
	w.Header().Set("Cache-Control", "private, no-store")
}

func clearBuyerCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

// ClearBuyerCookies удаляет cookie входа и обновления.
func ClearBuyerCookies(w http.ResponseWriter) {
	for _, name := range []string{httpkit.SessionCookie, RefreshCookie, staleSessionCookie} {
		clearBuyerCookie(w, name)
	}
}

func refreshKey(r *http.Request) string {
	cookie, err := r.Cookie(RefreshCookie)
	if err != nil {
		return ""
	}

	return cookie.Value
}
