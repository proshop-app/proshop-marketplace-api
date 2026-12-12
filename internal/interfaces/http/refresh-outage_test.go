package http_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	appidentity "github.com/proshop-app/proshop-marketplace/internal/application/identity"
	appoperator "github.com/proshop-app/proshop-marketplace/internal/application/operator"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/identity"
	transport "github.com/proshop-app/proshop-marketplace/internal/interfaces/http"
)

type unavailableIdentity struct {
	ports.IdentityTokens
	err error
}

type logoutHub struct {
	ports.IdentityHub
	wait <-chan struct{}
}

type logoutCipher struct {
	ports.RefreshCipher
}

type logoutRefreshStore struct {
	ports.IdentityRefreshStore
	discardErr error
}

func (s unavailableIdentity) Refresh(context.Context, string) (ports.IdentityAccess, error) {
	return ports.IdentityAccess{}, s.err
}

func (s unavailableIdentity) Bootstrap(context.Context, string, string) (ports.IdentityAccess, error) {
	return ports.IdentityAccess{}, s.err
}

func (h logoutHub) Revoke(ctx context.Context, _ string) error {
	if h.wait == nil {
		return nil
	}

	select {
	case <-ctx.Done():
	case <-h.wait:
	}

	return identity.ErrRefreshUnavailable
}

func (logoutCipher) Open(encrypted, _ string) (string, error) {
	return encrypted, nil
}

func (logoutRefreshStore) Claim(context.Context, string, string, string) (ports.IdentityRefresh, error) {
	return ports.IdentityRefresh{Encrypted: "hub-refresh"}, nil
}

func (s logoutRefreshStore) Discard(context.Context, string, string) error {
	return s.discardErr
}

func (logoutRefreshStore) Finish(context.Context, string, string, ports.IdentityRefresh) error {
	return nil
}

func TestIdentityUnavailableKeepsCookies(t *testing.T) {
	env := identityEnv(t, unavailableIdentity{err: identity.ErrRefreshUnavailable})
	for _, route := range []struct {
		method string
		path   string
		origin string
	}{
		{http.MethodGet, "/api/v1/me", ""},
		{http.MethodPost, "/api/v1/auth/refresh", ""},
		{http.MethodGet, sessionPath, "https://admin.example"},
		{http.MethodPost, sessionPath + "/refresh", "https://admin.example"},
	} {
		cookie := "__Host-mp_key=buyer-key; __Host-kvazar_operator_key=operator-key"
		response := operatorCall(t, env, route.method, route.path, "", cookie, route.origin)
		if response.status != http.StatusServiceUnavailable || len(response.header.Values("Set-Cookie")) != 0 {
			t.Errorf("%s %s: ожидался 503 с прежними cookie, получен %d", route.method, route.path, response.status)
		}
	}
}

func TestIdentityRefreshRejectionClearsCookies(t *testing.T) {
	env := identityEnv(t, unavailableIdentity{err: identity.ErrRefreshRejected})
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

func TestLogoutOutages(t *testing.T) {
	routes := []struct {
		name   string
		method string
		path   string
		origin string
		key    string
		access string
	}{
		{
			name:   "buyer",
			method: http.MethodPost,
			path:   "/api/v1/auth/logout",
			key:    "__Host-mp_key",
			access: "__Host-mp_access",
		},
		{
			name:   "operator",
			method: http.MethodDelete,
			path:   sessionPath,
			origin: "https://admin.example",
			key:    "__Host-kvazar_operator_key",
			access: "__Host-kvazar_operator",
		},
	}
	for _, route := range routes {
		t.Run(route.name, func(t *testing.T) {
			cookie := route.key + "=session-key; " + route.access + "=jwt"
			t.Run("hub", func(t *testing.T) {
				wait := make(chan struct{})
				defer close(wait)

				env := logoutEnv(t, logoutHub{wait: wait}, nil)
				response := operatorCall(t, env, route.method, route.path, "", cookie, route.origin)
				cleared := make(map[string]bool)
				for _, cookie := range (&http.Response{Header: response.header}).Cookies() {
					cleared[cookie.Name] = cookie.MaxAge < 0
				}
				if response.status != http.StatusNoContent || !cleared[route.key] || !cleared[route.access] {
					t.Fatalf("ожидался 204 с очисткой cookie, получен %d, удалены %v", response.status, cleared)
				}
			})
			t.Run("redis", func(t *testing.T) {
				env := logoutEnv(t, logoutHub{}, identity.ErrRefreshUnavailable)
				response := operatorCall(t, env, route.method, route.path, "", cookie, route.origin)
				if response.status != http.StatusServiceUnavailable || len(response.header.Values("Set-Cookie")) != 0 {
					t.Fatalf("ожидался 503 с прежними cookie, получен %d", response.status)
				}
			})
		})
	}
}

func logoutEnv(t *testing.T, hub logoutHub, discardErr error) *env {
	t.Helper()
	store := logoutRefreshStore{discardErr: discardErr}
	tokens := appidentity.NewTokens(hub, nil, store, logoutCipher{}, &fake.IDs{}, nil, 0)
	return identityEnv(t, tokens, func(deps *transport.Deps) {
		deps.Budget.RequestTimeout = time.Second
	})
}

func identityEnv(t *testing.T, tokens ports.IdentityTokens, options ...func(*transport.Deps)) *env {
	t.Helper()
	return newEnv(t, append(options, func(deps *transport.Deps) {
		auth := appbuyer.NewAuth(nil, nil, tokens, nil, nil, nil, testBuyerAuth)
		deps.Buyer.Auth = auth
		deps.Returns.Access = auth
		deps.SearchFeedback.Auth = auth
		deps.Operator.Auth = appoperator.NewAuth(tokens, nil, nil, nil, nil, nil, testOperator)
	})...)
}
