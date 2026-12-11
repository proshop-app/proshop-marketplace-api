package operator_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	appoperator "github.com/proshop-app/proshop-marketplace/internal/application/operator"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/operator"
)

type failedOperatorLogout struct {
	ports.IdentityTokens
	cause error
	keys  []string
}

func (s *failedOperatorLogout) Logout(_ context.Context, key string) error {
	s.keys = append(s.keys, key)
	return s.cause
}

func TestFailedCleanupIsObservable(t *testing.T) {
	for _, scenario := range []string{"профиль", "обновление"} {
		t.Run(scenario, func(t *testing.T) {
			var log bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&log, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })

			ctx := context.Background()
			clock := fake.NewClock(time.Now())
			tokens := &failedOperatorLogout{
				IdentityTokens: fake.NewIdentityTokens(clock),
				cause:          errors.New("отказ выхода оператора"),
			}
			auth := appoperator.NewAuth(
				tokens,
				nil,
				fake.NewLimiter(),
				fake.Passwords{},
				&fake.IDs{},
				clock,
				appoperator.Config{PasswordHash: "fake:secret"},
			)
			foreign, err := tokens.Open(ctx, "foreign-subject")
			if err != nil {
				t.Fatal(err)
			}
			var access ports.IdentityAccess
			if scenario == "профиль" {
				_, access, err = auth.Profile(ctx, "", foreign.Key)
			} else {
				_, access, err = auth.Refresh(ctx, foreign.Key)
			}
			if !errors.Is(err, operator.ErrUnauthorized) || len(tokens.keys) != 1 || tokens.keys[0] != access.Key {
				t.Fatalf("результат: %v, отзывов: %d", err, len(tokens.keys))
			}
			if !strings.Contains(log.String(), tokens.cause.Error()) {
				t.Fatalf("журнал отзыва: %s", &log)
			}
		})
	}
}

func TestSessionRotationExpiryRevocationAndRole(t *testing.T) {
	ctx := context.Background()
	clock := fake.NewClock(time.Now())
	tokens := fake.NewIdentityTokens(clock)
	cfg := appoperator.Config{
		Principal: operator.Principal{
			ID:    "op1",
			Email: "op@example.test",
			Name:  "Оператор",
			Role:  operator.Role,
		},
		PasswordHash: "fake:secret",
		SessionTTL:   time.Hour,
	}
	auth := appoperator.NewAuth(tokens, nil, fake.NewLimiter(), fake.Passwords{}, &fake.IDs{}, clock, cfg)
	if _, _, err := auth.Login(ctx, cfg.Principal.Email, "bad", "ip", ""); !errors.Is(err, operator.ErrUnauthorized) {
		t.Fatal(err)
	}
	principal, access, err := auth.Login(ctx, cfg.Principal.Email, "secret", "ip", "")
	if err != nil || principal != cfg.Principal || access.Token == "" || access.Key == "" {
		t.Fatalf("вход: %+v %v", principal, err)
	}
	_, rotated, err := auth.Login(ctx, cfg.Principal.Email, "secret", "ip", access.Key)
	if err != nil || rotated.Token == access.Token {
		t.Fatal("повторный вход", err)
	}
	if _, _, err := auth.Refresh(ctx, access.Key); err == nil {
		t.Fatal("предыдущий refresh не отозван")
	}
	if _, err := auth.Current(ctx, access.Token); err != nil {
		t.Fatal("старый JWT действует до exp", err)
	}
	clock.Advance(6 * time.Minute)
	if _, err := auth.Current(ctx, rotated.Token); !errors.Is(err, operator.ErrUnauthorized) {
		t.Fatal("срок JWT", err)
	}
	_, renewed, err := auth.Profile(ctx, rotated.Token, rotated.Key)
	if err != nil {
		t.Fatal("silent profile", err)
	}
	cfg.PasswordHash = "fake:new-secret"
	changed := appoperator.NewAuth(tokens, nil, fake.NewLimiter(), fake.Passwords{}, &fake.IDs{}, clock, cfg)
	if _, err := changed.Current(ctx, renewed.Token); !errors.Is(err, operator.ErrUnauthorized) {
		t.Fatal("смена пароля отзывает старый local subject", err)
	}
	if err := auth.Logout(ctx, renewed.Key); err != nil {
		t.Fatal(err)
	}
	if _, _, err := auth.Refresh(ctx, renewed.Key); err == nil {
		t.Fatal("refresh после выхода")
	}
	if _, err := auth.Current(ctx, renewed.Token); err != nil {
		t.Fatal("JWT после выхода действует до exp", err)
	}
	cfg.Principal.Role = "viewer"
	wrongRole := appoperator.NewAuth(tokens, nil, fake.NewLimiter(), fake.Passwords{}, &fake.IDs{}, clock, cfg)
	_, _, err = wrongRole.Login(ctx, cfg.Principal.Email, "new-secret", "ip", "")
	if !errors.Is(err, operator.ErrForbidden) {
		t.Fatal("роль", err)
	}
}

func TestLoginLimits(t *testing.T) {
	auth := appoperator.NewAuth(
		fake.NewIdentityTokens(fake.NewClock(time.Now())),
		nil,
		fake.NewLimiter(),
		fake.Passwords{},
		&fake.IDs{},
		fake.NewClock(time.Now()),
		appoperator.Config{PasswordHash: "fake:secret"},
	)
	for i := 0; i < 10; i++ {
		_, _, err := auth.Login(context.Background(), "unknown@example.test", "bad", "ip", "")
		if !errors.Is(err, operator.ErrUnauthorized) {
			t.Fatal(err)
		}
	}
	_, _, err := auth.Login(context.Background(), "unknown@example.test", "bad", "ip", "")
	if !errors.Is(err, operator.ErrLimited) {
		t.Fatal(err)
	}
}
