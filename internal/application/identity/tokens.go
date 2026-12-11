// Package identity — JWT-доступ приложений и защищённая ротация refresh хаба.
package identity

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/identity"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

// ErrRefreshBusy — другой экземпляр уже обрабатывает refresh.
var ErrRefreshBusy = errs.New(errs.Unavailable, "buyer.refresh_busy", "обновление доступа уже выполняется")

const refreshCleanupTimeout = 2 * time.Second

// Tokens — сценарии JWT-доступа и серверного хранения refresh.
type Tokens struct {
	hub        ports.IdentityHub
	identities ports.IdentityMappings
	refreshes  ports.IdentityRefreshStore
	cipher     ports.RefreshCipher
	ids        ports.IDs
	clock      ports.Clock
	ttl        time.Duration
	flights    singleflight.Group
}

// NewTokens собирает сценарии без зависимости приложения от инфраструктуры.
func NewTokens(
	hub ports.IdentityHub,
	identities ports.IdentityMappings,
	refreshes ports.IdentityRefreshStore,
	cipher ports.RefreshCipher,
	generator ports.IDs,
	clock ports.Clock,
	ttl time.Duration,
) *Tokens {
	return &Tokens{
		hub:        hub,
		identities: identities,
		refreshes:  refreshes,
		cipher:     cipher,
		ids:        generator,
		clock:      clock,
		ttl:        ttl,
	}
}

// Open вызывается только после подтверждения локального способа входа.
func (s *Tokens) Open(ctx context.Context, id string) (ports.IdentityAccess, error) {
	bundle, err := s.hub.Open(ctx, id)
	if err != nil {
		return ports.IdentityAccess{}, err
	}

	if err := s.identities.Bind(ctx, bundle.Claims.Subject, id); err != nil {
		s.revokeRefresh(ctx, bundle.Refresh)
		return ports.IdentityAccess{}, err
	}

	key := s.ids.NewToken()
	hash := identity.HashToken(key)
	encrypted, err := s.cipher.Seal(bundle.Refresh, hash)
	if err != nil {
		s.revokeRefresh(ctx, bundle.Refresh)
		return ports.IdentityAccess{}, err
	}

	end := s.clock.Now().Add(s.ttl)
	record := ports.IdentityRefresh{
		LocalID:   id,
		Subject:   bundle.Claims.Subject,
		Encrypted: encrypted,
		ExpiresAt: end,
	}
	if err := s.refreshes.Save(ctx, hash, record); err != nil {
		s.revokeRefresh(ctx, bundle.Refresh)
		return ports.IdentityAccess{}, err
	}

	return accessOf(bundle, key, id, end), nil
}

// Authenticate не читает Redis и не обращается за userinfo.
func (s *Tokens) Authenticate(ctx context.Context, token string) (ports.IdentityAccess, error) {
	return s.AuthenticateAfter(ctx, token, nil)
}

// AuthenticateAfter проверяет допуск до обращения к хранилищу привязок.
func (s *Tokens) AuthenticateAfter(
	ctx context.Context, token string, admit func(context.Context, string) error,
) (ports.IdentityAccess, error) {
	claims, err := s.hub.Claims(ctx, token, false)
	if err != nil {
		return ports.IdentityAccess{}, err
	}
	if admit != nil {
		if err := admit(ctx, claims.Subject); err != nil {
			return ports.IdentityAccess{}, err
		}
	}

	id, err := s.identities.Find(ctx, claims.Subject)
	if err != nil {
		return ports.IdentityAccess{}, err
	}

	return ports.IdentityAccess{
		LocalID: id,

		AccessExpiresAt: claims.ExpiresAt,
	}, nil
}

// Bootstrap обновляет только отсутствующий либо проверенный истёкший JWT.
func (s *Tokens) Bootstrap(ctx context.Context, token, key string) (ports.IdentityAccess, error) {
	if token != "" {
		session, err := s.Authenticate(ctx, token)
		if err == nil {
			return ports.IdentityAccess{
				Token:           token,
				LocalID:         session.LocalID,
				AccessExpiresAt: session.AccessExpiresAt,
			}, nil
		}

		if !errors.Is(err, identity.ErrAccessExpired) {
			return ports.IdentityAccess{}, err
		}
	}

	// Проверенный истёкший access не должен обновиться под чужим аккаунтом.
	if token != "" {
		claims, err := s.hub.Claims(ctx, token, true)
		if err != nil {
			return ports.IdentityAccess{}, err
		}

		id, err := s.identities.Find(ctx, claims.Subject)
		if err != nil {
			return ports.IdentityAccess{}, err
		}

		return s.refresh(ctx, key, id)
	}

	return s.Refresh(ctx, key)
}

// Refresh объединяет обмены внутри процесса; между экземплярами — атомарный Claim.
func (s *Tokens) Refresh(ctx context.Context, key string) (ports.IdentityAccess, error) {
	return s.refresh(ctx, key, "")
}

func (s *Tokens) refresh(ctx context.Context, key string, expected string) (ports.IdentityAccess, error) {
	if key == "" {
		return ports.IdentityAccess{}, identity.ErrUnauthorized
	}

	// Ожидаемый аккаунт входит в ключ: чужой bootstrap не присоединяется к обмену.
	flight := identity.HashToken(key) + ":" + expected
	result := s.flights.DoChan(flight, safego.GuardValue("identity.refresh", func() (any, error) {
		return s.exchange(ctx, key, expected)
	}))

	select {
	case <-ctx.Done():
		return ports.IdentityAccess{}, identity.ErrRefreshUnavailable.Wrap(ctx.Err())
	case value := <-result:
		if value.Err != nil {
			return ports.IdentityAccess{}, value.Err
		}

		return value.Val.(ports.IdentityAccess), nil
	}
}

func (s *Tokens) exchange(ctx context.Context, key string, expected string) (ports.IdentityAccess, error) {
	hash := identity.HashToken(key)
	owner := s.ids.NewToken()
	record, err := s.refreshes.Claim(ctx, hash, owner, expected)
	if err != nil {
		return ports.IdentityAccess{}, err
	}

	if !s.clock.Now().Before(record.ExpiresAt) || (expected != "" && record.LocalID != expected) {
		s.releaseRefresh(ctx, hash, owner, record)
		return ports.IdentityAccess{}, identity.ErrUnauthorized
	}

	id, err := s.identities.Find(ctx, record.Subject)
	if err != nil || id != record.LocalID {
		s.releaseRefresh(ctx, hash, owner, record)
		if err != nil {
			return ports.IdentityAccess{}, err
		}

		return ports.IdentityAccess{}, identity.ErrUnauthorized
	}

	plain, err := s.cipher.Open(record.Encrypted, hash)
	if err != nil {
		s.releaseRefresh(ctx, hash, owner, record)
		return ports.IdentityAccess{}, err
	}

	return s.rotate(ctx, key, hash, owner, plain, record)
}

func (s *Tokens) rotate(
	ctx context.Context,
	key, hash, owner, plain string,
	record ports.IdentityRefresh,
) (ports.IdentityAccess, error) {
	bundle, err := s.hub.Refresh(ctx, plain, record.Subject)
	if err != nil {
		if errs.CodeOf(err) == errs.Unauthorized {
			if discardErr := s.discardRefresh(ctx, hash, owner, record); discardErr != nil {
				return ports.IdentityAccess{}, discardErr
			}
			return ports.IdentityAccess{}, identity.ErrRefreshRejected.Wrap(err)
		}

		s.releaseRefresh(ctx, hash, owner, record)
		return ports.IdentityAccess{}, identity.ErrRefreshUnavailable.Wrap(err)
	}

	encrypted, err := s.cipher.Seal(bundle.Refresh, hash)
	if err != nil {
		s.releaseRefresh(ctx, hash, owner, record)
		return ports.IdentityAccess{}, identity.ErrRefreshUnavailable.Wrap(err)
	}

	next := record
	next.Encrypted = encrypted
	if err := s.refreshes.Finish(ctx, hash, owner, next); err != nil {
		if errors.Is(err, identity.ErrUnauthorized) {
			return ports.IdentityAccess{}, ErrRefreshBusy
		}

		s.releaseRefresh(ctx, hash, owner, record)
		return ports.IdentityAccess{}, identity.ErrRefreshUnavailable.Wrap(err)
	}

	return accessOf(bundle, key, record.LocalID, record.ExpiresAt), nil
}

// Logout удаляет актуальный refresh под тем же владением, что и при ротации.
func (s *Tokens) Logout(ctx context.Context, key string) error {
	if key == "" {
		return nil
	}

	hash := identity.HashToken(key)
	owner := s.ids.NewToken()
	record, err := s.refreshes.Claim(ctx, hash, owner, "")
	if errors.Is(err, identity.ErrUnauthorized) {
		return nil
	}
	if err != nil {
		if errs.CodeOf(err) == errs.Unavailable {
			return err
		}

		return identity.ErrRefreshUnavailable.Wrap(err)
	}

	if err := s.discardRefresh(ctx, hash, owner, record); err != nil {
		return err
	}

	// Срок HTTP-ответа не зависит от ответа хаба.
	safego.Go("identity.logout.revoke", func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshCleanupTimeout)
		defer cancel()

		plain, err := s.cipher.Open(record.Encrypted, hash)
		if err != nil {
			slog.WarnContext(cleanup, "не удалось расшифровать refresh для отзыва", slog.Any("error", err))
			return
		}

		s.revokeRefresh(cleanup, plain)
	})

	return nil
}

func accessOf(bundle ports.HubTokens, key string, id string, end time.Time) ports.IdentityAccess {
	return ports.IdentityAccess{
		Token:           bundle.Access,
		Key:             key,
		LocalID:         id,
		AccessExpiresAt: bundle.Claims.ExpiresAt,
		ExpiresAt:       end,
	}
}

// Hub позволяет повтор прежнего refresh после потери ответа. CAS сохраняет уже записанную ротацию.
func (s *Tokens) releaseRefresh(ctx context.Context, hash, owner string, record ports.IdentityRefresh) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshCleanupTimeout)
	defer cancel()

	err := s.refreshes.Finish(cleanup, hash, owner, record)
	if err != nil && !errors.Is(err, identity.ErrUnauthorized) {
		slog.WarnContext(cleanup, "не удалось освободить refresh", slog.Any("error", err))
	}
}

func (s *Tokens) discardRefresh(ctx context.Context, hash, owner string, record ports.IdentityRefresh) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshCleanupTimeout)
	defer cancel()

	if err := s.refreshes.Discard(cleanup, hash, owner); err != nil {
		s.releaseRefresh(ctx, hash, owner, record)
		return identity.ErrRefreshUnavailable.Wrap(err)
	}

	return nil
}

func (s *Tokens) revokeRefresh(ctx context.Context, refresh string) {
	if err := s.hub.Revoke(ctx, refresh); err != nil {
		slog.WarnContext(ctx, "не удалось отозвать refresh в хабе", slog.Any("error", err))
	}
}
