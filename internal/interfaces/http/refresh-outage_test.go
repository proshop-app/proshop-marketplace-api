package http_test

import (
	"context"
	"net/http"
	"testing"

	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
	appoperator "github.com/proshop-app/proshop-marketplace/internal/application/operator"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/identity"
	transport "github.com/proshop-app/proshop-marketplace/internal/interfaces/http"
)

type unavailableIdentity struct {
	ports.IdentityTokens
	err error
}

func (s unavailableIdentity) Refresh(context.Context, string) (ports.IdentityAccess, error) {
	return ports.IdentityAccess{}, s.err
}

func (s unavailableIdentity) Bootstrap(context.Context, string, string) (ports.IdentityAccess, error) {
	return ports.IdentityAccess{}, s.err
}

func (s unavailableIdentity) Logout(context.Context, string) error {
	return s.err
}

func TestIdentityUnavailableKeepsCookies(t *testing.T) {
	env := identityErrorEnv(t, identity.ErrRefreshUnavailable)
	for _, route := range []struct {
		method string
		path   string
		origin string
	}{
		{http.MethodGet, "/api/v1/me", ""},
		{http.MethodPost, "/api/v1/auth/refresh", ""},
		{http.MethodPost, "/api/v1/auth/logout", ""},
		{http.MethodGet, sessionPath, "https://admin.example"},
		{http.MethodPost, sessionPath + "/refresh", "https://admin.example"},
		{http.MethodDelete, sessionPath, "https://admin.example"},
	} {
		cookie := "__Host-mp_key=buyer-key; __Host-kvazar_operator_key=operator-key"
		response := operatorCall(t, env, route.method, route.path, "", cookie, route.origin)
		if response.status != http.StatusServiceUnavailable || len(response.header.Values("Set-Cookie")) != 0 {
			t.Errorf("%s %s: ожидался 503 с прежними cookie, получен %d", route.method, route.path, response.status)
		}
	}
}

func TestIdentityRefreshRejectionClearsCookies(t *testing.T) {
	env := identityErrorEnv(t, identity.ErrRefreshRejected)
	for _, route := range []struct {
		method string
		path   string
		origin string
		key    string
		access string
	}{
		{http.MethodGet, "/api/v1/me", "", "__Host-mp_key", "__Host-mp_access"},
		{http.MethodPost, "/api/v1/auth/refresh", "", "__Host-mp_key", "__Host-mp_access"},
		{http.MethodGet, sessionPath, "https://admin.example", "__Host-kvazar_operator_key", "__Host-kvazar_operator"},
		{
			http.MethodPost,
			sessionPath + "/refresh",
			"https://admin.example",
			"__Host-kvazar_operator_key",
			"__Host-kvazar_operator",
		},
	} {
		response := operatorCall(t, env, route.method, route.path, "", route.key+"=session-key", route.origin)
		cleared := make(map[string]bool)
		for _, cookie := range (&http.Response{Header: response.header}).Cookies() {
			cleared[cookie.Name] = cookie.MaxAge < 0
		}
		if response.status != http.StatusUnauthorized || !cleared[route.key] || !cleared[route.access] {
			t.Errorf("%s %s: ожидался 401 с очисткой cookie, получен %d", route.method, route.path, response.status)
		}
	}
}

func identityErrorEnv(t *testing.T, err error) *env {
	t.Helper()
	tokens := unavailableIdentity{err: err}
	return newEnv(t, func(deps *transport.Deps) {
		deps.Auth = appbuyer.NewAuth(nil, nil, tokens, nil, nil, nil, testBuyerAuth)
		deps.OperatorAuth = appoperator.NewAuth(tokens, nil, nil, nil, nil, testOperator)
	})
}
