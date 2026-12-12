package http_test

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	transport "github.com/proshop-app/proshop-marketplace/internal/interfaces/http"
)

type liveRefundSession struct {
	active atomic.Bool
}

func (s *liveRefundSession) Active(_ context.Context, _, _ string) (bool, error) {
	return s.active.Load(), nil
}

func TestMoneyRefundRetryRequiresLiveNamedSession(t *testing.T) {
	const retry = "/api/v1/operator/money-refunds/00000000-0000-4000-8000-000000000023/retry"
	const origin = "https://admin.example"
	current := &liveRefundSession{}
	e := newEnv(t, func(deps *transport.Deps) {
		deps.Operator.Auth = testOperatorAuth(fake.NewClock(t0), &fake.IDs{}, current)
	})
	credentials := `{"email":"op@example.test","password":"password"}`
	login := operatorCall(t, e, http.MethodPost, sessionPath, credentials, "", origin)
	cookies := (&http.Response{Header: login.header}).Cookies()
	if login.status != http.StatusOK || len(cookies) != 2 {
		t.Fatal("не получена сессия оператора")
	}
	cookie := cookies[0].Name + "=" + cookies[0].Value + "; " + cookies[1].Name + "=" + cookies[1].Value
	result := operatorCall(t, e, http.MethodPost, retry, "{}", cookie, origin)
	if result.status != http.StatusUnauthorized {
		t.Fatalf("отозванная сессия: %d", result.status)
	}
	current.active.Store(true)
	cross := operatorCall(t, e, http.MethodPost, retry, "{}", cookie, "https://other.example")
	if cross.status != http.StatusForbidden {
		t.Fatalf("чужой origin: %d", cross.status)
	}
	allowed := operatorCall(t, e, http.MethodPost, retry, "{}", cookie, origin)
	if allowed.status != http.StatusBadRequest {
		t.Fatalf("сессия допущена до проверки тела: %d", allowed.status)
	}
	request, err := http.NewRequest(http.MethodPost, e.server.URL+retry, strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("служебный доступ к мутации: %d", response.StatusCode)
	}
}
