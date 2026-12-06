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
	revokeErr  error
	entered    chan struct{}
	release    chan struct{}
}

type mappings struct {
	err     error
	bindErr error
}

type cipher struct{}

type refreshStore struct {
	mu        sync.Mutex
	record    ports.IdentityRefresh
	owner     string
	deleted   bool
	finishErr error
	deleteErr error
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

func (h *hub) Refresh(_ context.Context, _ string, subject string) (ports.HubTokens, error) {
	h.calls.Add(1)
	if h.entered != nil {
		close(h.entered)
		<-h.release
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

func (h *hub) Revoke(context.Context, string) error                        { return h.revokeErr }
func (m *mappings) Bind(context.Context, string, string) error             { return m.bindErr }
func (m *mappings) Find(_ context.Context, subject string) (string, error) { return subject, m.err }
func (cipher) Seal(plain, binding string) (string, error)                  { return plain + ":" + binding, nil }
func (cipher) Open(_ string, _ string) (string, error)                     { return "refresh", nil }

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

func (s *refreshStore) Delete(_ context.Context, _ string) (ports.IdentityRefresh, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deleteErr != nil {
		return ports.IdentityRefresh{}, s.deleteErr
	}
	if s.deleted {
		return ports.IdentityRefresh{}, identity.ErrUnauthorized
	}
	s.deleted = true

	return s.record, nil
}

func service(h *hub, m *mappings, s *refreshStore) *appidentity.Tokens {
	return appidentity.NewTokens(h, m, s, cipher{}, &fake.IDs{}, fake.NewClock(time.Now()), time.Hour)
}

func TestFailedCleanupIsObservable(t *testing.T) {
	revoke := errors.New("отказ отзыва")
	finish := errors.New("отказ записи refresh")
	remove := errors.New("отказ удаления refresh")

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
	t.Run("отзыв и удаление после обмена", func(t *testing.T) {
		log := captureCleanupLog(t)
		h := &hub{revokeErr: revoke}
		s := &refreshStore{finishErr: finish, deleteErr: remove}
		tokens := service(h, &mappings{}, s)
		access, err := tokens.Open(context.Background(), "account-one")
		if err != nil {
			t.Fatal(err)
		}
		_, err = tokens.Refresh(context.Background(), access.Key)
		if !errors.Is(err, identity.ErrUnauthorized) || !errors.Is(err, finish) || h.calls.Load() != 1 {
			t.Errorf("ошибка после обмена: %v, обменов: %d", err, h.calls.Load())
		}
		if !strings.Contains(log.String(), revoke.Error()) || !strings.Contains(log.String(), remove.Error()) {
			t.Fatalf("журнал очистки после обмена: %s", log)
		}
	})
	t.Run("удаление просроченного refresh", func(t *testing.T) {
		log := captureCleanupLog(t)
		h, s := &hub{}, &refreshStore{deleteErr: remove}
		tokens := service(h, &mappings{}, s)
		access, err := tokens.Open(context.Background(), "account-one")
		if err != nil {
			t.Fatal(err)
		}
		s.record.ExpiresAt = time.Now().Add(-time.Hour)
		_, err = tokens.Refresh(context.Background(), access.Key)
		if !errors.Is(err, identity.ErrUnauthorized) || h.calls.Load() != 0 ||
			!strings.Contains(log.String(), remove.Error()) {
			t.Fatalf("ошибка с просроченным refresh: %v, обменов: %d, журнал: %s", err, h.calls.Load(), log)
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

func TestUnknownExchangeOutcomeNeverRetriesOldRefresh(t *testing.T) {
	h, m, s := &hub{refreshErr: unavailable}, &mappings{}, &refreshStore{}
	tokens := service(h, m, s)
	access, _ := tokens.Open(context.Background(), "account-one")
	if _, err := tokens.Refresh(context.Background(), access.Key); !errors.Is(err, identity.ErrUnauthorized) {
		t.Fatal(err)
	}
	h.refreshErr = nil
	for range 3 {
		if _, err := tokens.Refresh(context.Background(), access.Key); !errors.Is(err, identity.ErrUnauthorized) {
			t.Fatal("неопределённый обмен требует входа, а не вечного busy", err)
		}
	}
	if h.calls.Load() != 1 {
		t.Fatal("старый refresh был отправлен повторно")
	}
	fresh, err := tokens.Open(context.Background(), "account-one")
	if err != nil {
		t.Fatal("новый вход после восстановления hub должен работать", err)
	}
	if _, err := tokens.Refresh(context.Background(), fresh.Key); err != nil || h.calls.Load() != 2 {
		t.Fatal("новый вход должен получить собственный рабочий refresh", err)
	}
}

func TestLogoutDuringRefreshCannotResurrectRecord(t *testing.T) {
	h := &hub{entered: make(chan struct{}), release: make(chan struct{})}
	tokens := service(h, &mappings{}, &refreshStore{})
	access, _ := tokens.Open(context.Background(), "account-one")
	done := make(chan error, 1)
	go func() {
		_, err := tokens.Refresh(context.Background(), access.Key)
		done <- err
	}()
	<-h.entered
	if err := tokens.Logout(context.Background(), access.Key); err != nil {
		t.Fatal(err)
	}
	close(h.release)
	if err := <-done; !errors.Is(err, identity.ErrUnauthorized) {
		t.Fatal("Finish воскресил удалённую запись", err)
	}
	if _, err := tokens.Refresh(context.Background(), access.Key); !errors.Is(err, identity.ErrUnauthorized) {
		t.Fatal(err)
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
		t.Fatalf("незавершённый обмен должен оставаться busy: %v, итог обмена: %v", err, <-done)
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
