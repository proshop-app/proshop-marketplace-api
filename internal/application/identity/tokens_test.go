package identity_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	appidentity "github.com/proshop-app/proshop-marketplace/internal/application/identity"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/identity"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

var unavailable = errs.New(errs.Unavailable, "test.unavailable", "недоступно")

type hub struct {
	calls      atomic.Int32
	refreshErr error
	exchange   func(string, int32) error
	revokeErr  error
	entered    chan struct{}
	release    chan struct{}
}

type mappings struct {
	err     error
	bindErr error
	finds   atomic.Int32
}

type cipher struct{}

type revokeLog chan string

type refreshStore struct {
	mu        sync.Mutex
	record    ports.IdentityRefresh
	owner     string
	deleted   bool
	finishErr error
}

func (h *hub) Open(_ context.Context, id string) (ports.HubTokens, error) {
	return ports.HubTokens{
		Access:  "jwt",
		Refresh: "refresh",
		Claims: ports.HubClaims{
			Subject:   id,
			ExpiresAt: time.Now().Add(time.Minute),
		},
	}, nil
}

func (h *hub) Claims(_ context.Context, token string, allowExpired bool) (ports.HubClaims, error) {
	if token == "forged" {
		return ports.HubClaims{}, identity.ErrUnauthorized
	}
	if !allowExpired && token == "expired" {
		return ports.HubClaims{}, identity.ErrAccessExpired
	}

	return ports.HubClaims{
		Subject:   "account-one",
		ExpiresAt: time.Now().Add(time.Minute),
	}, nil
}

func (h *hub) Refresh(_ context.Context, token string, subject string) (ports.HubTokens, error) {
	attempt := h.calls.Add(1)
	if h.entered != nil {
		close(h.entered)
		<-h.release
	}
	if h.exchange != nil {
		if err := h.exchange(token, attempt); err != nil {
			return ports.HubTokens{}, err
		}
	}
	if h.refreshErr != nil {
		return ports.HubTokens{}, h.refreshErr
	}

	return ports.HubTokens{
		Access:  "new-jwt",
		Refresh: "new-refresh",
		Claims: ports.HubClaims{
			Subject:   subject,
			ExpiresAt: time.Now().Add(time.Minute),
		},
	}, nil
}

func (h *hub) Revoke(context.Context, string) error            { return h.revokeErr }
func (m *mappings) Bind(context.Context, string, string) error { return m.bindErr }
func (m *mappings) Find(_ context.Context, subject string) (string, error) {
	m.finds.Add(1)
	return subject, m.err
}

func (cipher) Seal(plain, binding string) (string, error) { return plain + ":" + binding, nil }
func (cipher) Open(encrypted, binding string) (string, error) {
	plain, ok := strings.CutSuffix(encrypted, ":"+binding)
	if !ok {
		return "", errors.New("неверная привязка refresh")
	}
	return plain, nil
}

func (log revokeLog) Write(data []byte) (int, error) {
	log <- string(data)
	return len(data), nil
}

func (s *refreshStore) Save(_ context.Context, _ string, record ports.IdentityRefresh) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record = record
	s.deleted = false
	s.owner = ""

	return nil
}

func (s *refreshStore) Claim(_ context.Context, _, owner, expected string) (ports.IdentityRefresh, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deleted || (expected != "" && expected != s.record.LocalID) {
		return ports.IdentityRefresh{}, identity.ErrUnauthorized
	}
	if s.owner != "" {
		return ports.IdentityRefresh{}, appidentity.ErrRefreshBusy
	}
	s.owner = owner

	return s.record, nil
}

func (s *refreshStore) Finish(_ context.Context, _, owner string, record ports.IdentityRefresh) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finishErr != nil {
		return s.finishErr
	}
	if s.deleted || owner != s.owner {
		return identity.ErrUnauthorized
	}
	s.record = record
	s.owner = ""

	return nil
}

func (s *refreshStore) Discard(_ context.Context, _, owner string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deleted {
		return nil
	}
	if owner != s.owner {
		return appidentity.ErrRefreshBusy
	}
	s.deleted = true

	return nil
}

func service(h *hub, m *mappings, s *refreshStore) *appidentity.Tokens {
	return appidentity.NewTokens(h, m, s, cipher{}, &fake.IDs{}, fake.NewClock(time.Now()), time.Hour)
}

func TestAdmissionRunsAfterJWTVerificationAndBeforeMapping(t *testing.T) {
	m := &mappings{}
	tokens := service(&hub{}, m, nil)
	ctx := context.Background()
	refused := errors.New("лимит исчерпан")
	calls := 0
	admit := func(_ context.Context, subject string) error {
		calls++
		if subject != "account-one" {
			t.Fatalf("допуск проверен для %q", subject)
		}
		return refused
	}
	_, err := tokens.AuthenticateAfter(ctx, "forged", admit)
	if !errors.Is(err, identity.ErrUnauthorized) || calls != 0 {
		t.Fatalf("непроверенный JWT: %v, вызовов допуска %d", err, calls)
	}
	if _, err := tokens.AuthenticateAfter(ctx, "jwt", admit); !errors.Is(err, refused) || calls != 1 {
		t.Fatalf("проверенный JWT: %v, вызовов допуска %d", err, calls)
	}
	if m.finds.Load() != 0 {
		t.Fatalf("чтений привязки после отказа: %d", m.finds.Load())
	}
}

func TestFailedCleanupIsObservable(t *testing.T) {
	revoke := errors.New("отказ отзыва")
	finish := errors.New("отказ записи refresh")

	t.Run("отзыв после ошибки входа", func(t *testing.T) {
		log := captureCleanupLog(t)
		tokens := service(&hub{revokeErr: revoke}, &mappings{bindErr: unavailable}, &refreshStore{})
		_, err := tokens.Open(context.Background(), "account-one")
		if !errors.Is(err, unavailable) || !strings.Contains(log.String(), revoke.Error()) {
			t.Fatalf("ошибка входа: %v, журнал: %s", err, log)
		}
	})
	t.Run("освобождение до обмена", func(t *testing.T) {
		log := captureCleanupLog(t)
		h, m, s := &hub{}, &mappings{}, &refreshStore{finishErr: finish}
		tokens := service(h, m, s)
		access, err := tokens.Open(context.Background(), "account-one")
		if err != nil {
			t.Fatal(err)
		}
		m.err = unavailable
		_, err = tokens.Refresh(context.Background(), access.Key)
		if !errors.Is(err, unavailable) || h.calls.Load() != 0 || !strings.Contains(log.String(), finish.Error()) {
			t.Fatalf("ошибка до обмена: %v, обменов: %d, журнал: %s", err, h.calls.Load(), log)
		}
	})
	t.Run("освобождение после ошибки записи результата", func(t *testing.T) {
		log := captureCleanupLog(t)
		h := &hub{}
		tokens := service(h, &mappings{}, &refreshStore{finishErr: finish})
		access, err := tokens.Open(context.Background(), "account-one")
		if err != nil {
			t.Fatal(err)
		}
		_, err = tokens.Refresh(context.Background(), access.Key)
		if errs.CodeOf(err) != errs.Unavailable || !errors.Is(err, finish) || h.calls.Load() != 1 {
			t.Errorf("ошибка после обмена: %v, обменов: %d", err, h.calls.Load())
		}
		if !strings.Contains(log.String(), finish.Error()) {
			t.Fatalf("журнал освобождения обмена: %s", log)
		}
	})
}

func captureCleanupLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &log
}

func TestPreexchangeFailureCanRetryWithoutLosingRefresh(t *testing.T) {
	h, m, s := &hub{}, &mappings{}, &refreshStore{}
	tokens := service(h, m, s)
	access, err := tokens.Open(context.Background(), "account-one")
	if err != nil {
		t.Fatal(err)
	}
	m.err = unavailable
	if _, err := tokens.Refresh(context.Background(), access.Key); !errors.Is(err, unavailable) {
		t.Fatal("ошибка mapping должна остаться unavailable", err)
	}
	m.err = nil
	if _, err := tokens.Refresh(context.Background(), access.Key); err != nil || h.calls.Load() != 1 {
		t.Fatal("после восстановления повтор безопасен до первого обмена", err, h.calls.Load())
	}
}

func TestTemporaryRefreshFailureRetainsSession(t *testing.T) {
	ctx := context.Background()
	h := &hub{refreshErr: unavailable}
	store := &refreshStore{}
	tokens := service(h, &mappings{}, store)
	access, err := tokens.Open(ctx, "account-one")
	if err != nil {
		t.Fatal(err)
	}

	before := store.record
	if _, err := tokens.Refresh(ctx, access.Key); errs.CodeOf(err) != errs.Unavailable {
		t.Errorf("временный отказ: %v", err)
	}
	if store.deleted || store.owner != "" || store.record != before {
		t.Fatal("исходный refresh и TTL должны сохраниться, отметка обмена должна освободиться")
	}
}

func TestConfirmedRefreshRefusalEndsSessionAfterOutage(t *testing.T) {
	ctx := context.Background()
	h := &hub{refreshErr: unavailable}
	tokens := service(h, &mappings{}, &refreshStore{})
	access, err := tokens.Open(ctx, "account-one")
	if err != nil {
		t.Fatal(err)
	}

	_, _ = tokens.Refresh(ctx, access.Key)
	h.refreshErr = identity.ErrUnauthorized
	if _, err := tokens.Refresh(ctx, access.Key); errs.CodeOf(err) != errs.Unauthorized {
		t.Errorf("подтверждённый отказ: %v", err)
	}
	if _, err := tokens.Refresh(ctx, access.Key); errs.CodeOf(err) != errs.Unauthorized {
		t.Errorf("после подтверждённого отказа сессия должна завершиться: %v", err)
	}
	if h.calls.Load() != 2 {
		t.Fatal("подтверждение должно прийти от hub, после него обменов быть не должно", h.calls.Load())
	}
}

func TestLostRefreshResponseCanReplayOriginalSecret(t *testing.T) {
	ctx := context.Background()
	h := &hub{
		exchange: func(token string, attempt int32) error {
			switch {
			case token != "refresh":
				return identity.ErrUnauthorized
			case attempt == 1:
				// Hub уже выпустил пару, но ответ потерялся.
				return unavailable
			default:
				// Повтор прежнего секрета возвращает выпущенную пару.
				return nil
			}
		},
	}
	store := &refreshStore{}
	tokens := service(h, &mappings{}, store)
	access, err := tokens.Open(ctx, "account-one")
	if err != nil {
		t.Fatal(err)
	}

	_, _ = tokens.Refresh(ctx, access.Key)
	renewed, err := service(h, &mappings{}, store).Refresh(ctx, access.Key)
	if err != nil || renewed.Token != "new-jwt" || renewed.Key != access.Key || h.calls.Load() != 2 {
		t.Fatalf("повтор на другой реплике должен вернуть выпущенную пару: %v", err)
	}
	if !strings.HasPrefix(store.record.Encrypted, "new-refresh:") {
		t.Fatal("успешный обмен должен записать новый секрет")
	}
}

func TestTemporaryRevokeFailureEndsSession(t *testing.T) {
	log := make(revokeLog, 1)
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	ctx := context.Background()
	h := &hub{revokeErr: unavailable}
	store := &refreshStore{}
	tokens := service(h, &mappings{}, store)
	access, err := tokens.Open(ctx, "account-one")
	if err != nil {
		t.Fatal(err)
	}

	if err := tokens.Logout(ctx, access.Key); err != nil {
		t.Fatalf("временный отказ отзыва: %v", err)
	}
	if !store.deleted {
		t.Fatal("локальная запись должна быть удалена")
	}
	if _, err := tokens.Refresh(ctx, access.Key); !errors.Is(err, identity.ErrUnauthorized) {
		t.Fatal("удалённый ключ не должен продлевать сессию", err)
	}
	select {
	case entry := <-log:
		if !strings.Contains(entry, `"level":"WARN"`) || !strings.Contains(entry, unavailable.Error()) {
			t.Fatalf("отказ отзыва должен попасть в WARN: %s", entry)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("сбой отзыва не записан в журнал")
	}
}

func TestLogoutWaitsForRefreshOwnership(t *testing.T) {
	h := &hub{entered: make(chan struct{}), release: make(chan struct{})}
	tokens := service(h, &mappings{}, &refreshStore{})
	access, _ := tokens.Open(context.Background(), "account-one")
	done := make(chan error, 1)
	go func() {
		_, err := tokens.Refresh(context.Background(), access.Key)
		done <- err
	}()
	<-h.entered
	logoutErr := tokens.Logout(context.Background(), access.Key)
	close(h.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !errors.Is(logoutErr, appidentity.ErrRefreshBusy) {
		t.Fatal("выход должен дождаться владельца обмена", logoutErr)
	}
	if err := tokens.Logout(context.Background(), access.Key); err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Refresh(context.Background(), access.Key); !errors.Is(err, identity.ErrUnauthorized) {
		t.Fatal("успешный выход должен завершить сессию", err)
	}
}

func TestAnotherInstanceWithActiveExchangeRemainsBusy(t *testing.T) {
	h := &hub{
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	store := &refreshStore{}
	first := service(h, &mappings{}, store)
	second := service(h, &mappings{}, store)
	access, err := first.Open(context.Background(), "account-one")
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, exchangeErr := first.Refresh(context.Background(), access.Key)
		done <- exchangeErr
	}()
	<-h.entered

	if _, err := second.Refresh(context.Background(), access.Key); !errors.Is(err, appidentity.ErrRefreshBusy) {
		close(h.release)
		<-done
		t.Fatal("незавершённый обмен должен оставаться busy", err)
	}

	close(h.release)
	if err := <-done; err != nil {
		t.Fatal("ожидающий запрос не должен закрыть живой обмен", err)
	}
	if h.calls.Load() != 1 {
		t.Fatal("одновременный обмен вызвал hub повторно")
	}
}

func TestExpiredJWTAndForeignKeyDoNotTouchForeignRefresh(t *testing.T) {
	h, s := &hub{}, &refreshStore{}
	tokens := service(h, &mappings{}, s)
	access, _ := tokens.Open(context.Background(), "account-two")
	_, err := tokens.Bootstrap(context.Background(), "expired", access.Key)
	if !errors.Is(err, identity.ErrUnauthorized) {
		t.Fatal(err)
	}
	if h.calls.Load() != 0 {
		t.Fatal("чужой refresh отправлен в hub")
	}
	if _, err := tokens.Refresh(context.Background(), access.Key); err != nil {
		t.Fatal("чужой bootstrap не должен портить запись", err)
	}
}
