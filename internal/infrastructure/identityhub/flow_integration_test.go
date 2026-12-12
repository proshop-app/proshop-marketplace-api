//go:build integration

package identityhub_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	appidentity "github.com/proshop-app/proshop-marketplace/internal/application/identity"
	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/domain/identity"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/clock"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/identityhub"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/pgtest"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/random"
	cache "github.com/proshop-app/proshop-marketplace/internal/infrastructure/redis"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

type lostHubReply struct {
	drop atomic.Bool
	jwt  chan string
}

func (l *lostHubReply) RoundTrip(req *http.Request) (*http.Response, error) {
	response, err := http.DefaultTransport.RoundTrip(req)
	if err != nil || !strings.HasSuffix(req.URL.Path, "/oauth/token") || !l.drop.Swap(false) {
		return response, err
	}
	defer func() { _ = response.Body.Close() }()

	var reply struct {
		Access string `json:"access_token"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(response.Body).Decode(&reply) != nil {
		return nil, errors.New("hub не выпустил пару для потерянного ответа")
	}
	l.jwt <- reply.Access

	return nil, io.ErrUnexpectedEOF
}

func TestRealHubBuyerFlow(t *testing.T) {
	if os.Getenv("IDENTITY_HUB_INTEGRATION") != "1" {
		t.Skip("нужен отдельный локальный hub и IDENTITY_HUB_INTEGRATION=1")
	}

	ctx := context.Background()
	pool := pgtest.Pool(t)
	redis, err := cache.Open(ctx, os.Getenv("TEST_REDIS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = redis.Close() })
	clientID := "marketplace-test"
	hubURL := os.Getenv("TEST_IDENTITY_HUB_URL")
	config := identityhub.Config{
		Realm:    "marketplace",
		URL:      hubURL,
		ClientID: clientID,
		Secret:   strings.Repeat("test-marketplace-secret-", 3),
	}
	reply := &lostHubReply{jwt: make(chan string, 1)}
	gateway := identityhub.New(config, &http.Client{
		Timeout:   5 * time.Second,
		Transport: reply,
	})
	cipher, err := identityhub.NewCipher(
		base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))),
		hubURL+":"+clientID,
	)
	if err != nil {
		t.Fatal(err)
	}
	mapping := postgres.NewIdentityMappings(core.Single(pool), hubURL+"/realms/marketplace", clientID)
	prefix := "idh05:" + string(random.IDs{}.NewUUID()) + ":"
	refreshes := cache.NewIdentityRefreshes(redis, prefix)
	tokens := appidentity.NewTokens(gateway, mapping, refreshes, cipher, random.IDs{}, clock.System{}, time.Hour)
	calls := fake.NewCalls()
	auth := appbuyer.NewAuth(
		postgres.NewUnitOfWork(pool),
		calls,
		tokens,
		fake.NewLimiter(),
		random.IDs{},
		clock.System{},
		appbuyer.AuthConfig{
			ChallengeTTL:  time.Minute,
			CheckInterval: time.Nanosecond,
			PhoneLimit:    appbuyer.Limit{Count: 10, Window: time.Minute},
			IPLimit:       appbuyer.Limit{Count: 10, Window: time.Minute},
		},
	)

	issued := issueBuyerAccess(ctx, t, auth, calls)
	t.Cleanup(func() { _ = tokens.Logout(context.Background(), issued.Key) })
	assertBuyerAccess(ctx, t, auth, issued)
	assertBuyerRefreshStored(ctx, t, redis, prefix, issued)
	renewed := renewBuyerAccess(ctx, t, auth, issued, reply)

	// Два экземпляра используют атомарный Redis Claim, без повторения старого refresh.
	second := appidentity.NewTokens(gateway, mapping, refreshes, cipher, random.IDs{}, clock.System{}, time.Hour)
	assertConcurrentBuyerRefresh(ctx, t, issued.Key, tokens, second)

	if err := auth.Logout(ctx, issued.Key); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Refresh(ctx, issued.Key); !errors.Is(err, identity.ErrUnauthorized) {
		t.Fatalf("logout должен закрыть refresh: %v", err)
	}
	if _, err := auth.Authenticate(ctx, renewed.Token); err != nil {
		t.Fatalf("access после logout действует до exp: %v", err)
	}
	if err := redis.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Authenticate(ctx, renewed.Token); err != nil {
		t.Fatalf("JWT access зависит от Redis: %v", err)
	}
}

func issueBuyerAccess(
	ctx context.Context,
	t *testing.T,
	auth *appbuyer.Auth,
	calls *fake.Calls,
) appbuyer.IssuedSession {
	t.Helper()

	challenge, err := auth.StartLogin(ctx, "+7 925 123-45-67", "")
	if err != nil {
		t.Fatal(err)
	}
	calls.Set("ref-1", buyer.CallConfirmed)
	result, err := auth.CheckLogin(ctx, challenge.ID)
	if err != nil || result.Session == nil {
		t.Fatalf("локальная проверка -> hub: %v", err)
	}
	return *result.Session
}

func assertBuyerAccess(ctx context.Context, t *testing.T, auth *appbuyer.Auth, issued appbuyer.IssuedSession) {
	t.Helper()

	if len(strings.Split(issued.Token, ".")) != 3 || len(issued.Key) != 43 {
		t.Fatal("нужны настоящий JWT и отдельный случайный браузерный ключ")
	}
	access, err := auth.Authenticate(ctx, issued.Token)
	if err != nil || access.BuyerID != issued.Buyer.ID {
		t.Fatalf("mapping JWT -> локальный buyer: %v", err)
	}
	if _, err := auth.Authenticate(ctx, issued.Key); !errors.Is(err, identity.ErrUnauthorized) {
		t.Fatal("ключ refresh принят вместо access")
	}
}

func assertBuyerRefreshStored(
	ctx context.Context,
	t *testing.T,
	redis *goredis.Client,
	prefix string,
	issued appbuyer.IssuedSession,
) {
	t.Helper()

	keys, err := redis.Keys(ctx, prefix+"*").Result()
	if err != nil || len(keys) != 1 {
		t.Fatalf("ожидалась одна refresh-запись: %v", err)
	}
	raw, err := redis.Get(ctx, keys[0]).Result()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, issued.Token) || strings.Contains(raw, issued.Key) ||
		strings.Contains(raw, "refresh_token") {
		t.Fatal("секрет/Access JWT попал в Redis открытым текстом")
	}
}

func renewBuyerAccess(
	ctx context.Context,
	t *testing.T,
	auth *appbuyer.Auth,
	issued appbuyer.IssuedSession,
	reply *lostHubReply,
) appbuyer.IssuedSession {
	t.Helper()

	// Реальное криптографическое истечение, без подмены JWT/часов адаптера.
	time.Sleep(time.Until(issued.AccessExpiresAt) + 30*time.Millisecond)
	if _, err := auth.Authenticate(ctx, issued.Token); !errors.Is(err, identity.ErrAccessExpired) {
		t.Fatalf("истёкший access должен быть отклонён: %v", err)
	}
	reply.drop.Store(true)
	if _, err := auth.Bootstrap(ctx, issued.Token, issued.Key); errs.CodeOf(err) != errs.Unavailable {
		t.Fatalf("потерянный ответ hub: %v", err)
	}
	var lostJWT string
	select {
	case lostJWT = <-reply.jwt:
	default:
		t.Fatal("hub должен успеть выпустить пару до потери ответа")
	}
	renewed, err := auth.Bootstrap(ctx, issued.Token, issued.Key)
	if err != nil || renewed.Token != lostJWT || renewed.Buyer.ID != issued.Buyer.ID {
		t.Fatalf("silent me: %v", err)
	}
	if _, err := auth.Bootstrap(ctx, "forged.jwt.invalid", issued.Key); !errors.Is(err, identity.ErrUnauthorized) {
		t.Fatal("поддельный JWT молча восстановлен")
	}
	return renewed
}

func assertConcurrentBuyerRefresh(ctx context.Context, t *testing.T, key string, services ...*appidentity.Tokens) {
	t.Helper()

	var wg sync.WaitGroup
	failures := make(chan error, len(services))
	for _, service := range services {
		wg.Add(1)
		go func(service *appidentity.Tokens) {
			defer wg.Done()
			_, err := service.Refresh(ctx, key)
			failures <- err
		}(service)
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatalf("конкурентный refresh: %v", err)
		}
	}
}
