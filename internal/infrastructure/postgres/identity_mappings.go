package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/proshop-app/proshop-marketplace/internal/domain/identity"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
)

const (
	bindBuyerIdentity = `
        INSERT INTO identity_bindings (issuer, client_id, subject, local_id)
        VALUES ($1, $2, $3, $4)
        ON CONFLICT (issuer, client_id, subject) DO NOTHING`
	findBuyerIdentity = `
        SELECT local_id FROM identity_bindings
        WHERE issuer = $1 AND client_id = $2 AND subject = $3`
)

// IdentityMappings — scope задан конфигурацией, а не содержимым JWT.
type IdentityMappings struct {
	source *core.ConnectionSource
	issuer string
	client string
}

// NewIdentityMappings отделяет mapping по issuer и backend-клиенту.
func NewIdentityMappings(pool *core.ClassPool, issuer, client string) *IdentityMappings {
	return &IdentityMappings{
		source: core.NewConnectionSource(pool),
		issuer: issuer,
		client: client,
	}
}

// Bind никогда не перепривязывает уже известный hub subject.
func (s *IdentityMappings) Bind(ctx context.Context, subject string, id string) error {
	err := s.source.WithNativeConnection(ctx, func(ctx context.Context, conn *pgx.Conn) error {
		if _, err := conn.Exec(ctx, bindBuyerIdentity, s.issuer, s.client, subject, id); err != nil {
			return err
		}

		found, err := s.find(ctx, conn, subject)
		if err != nil {
			return err
		}
		if found != id {
			return identity.ErrUnauthorized
		}

		return nil
	})
	if err != nil && !errors.Is(err, identity.ErrUnauthorized) {
		return ErrIdentityStorage.Wrap(err)
	}

	return err
}

// Find не ищет пользователя по телефону или почте.
func (s *IdentityMappings) Find(ctx context.Context, subject string) (string, error) {
	var id string

	err := s.source.WithNativeConnection(ctx, func(ctx context.Context, conn *pgx.Conn) error {
		var err error
		id, err = s.find(ctx, conn, subject)
		return err
	})
	if err != nil && !errors.Is(err, identity.ErrUnauthorized) {
		return "", ErrIdentityStorage.Wrap(err)
	}

	return id, err
}

func (s *IdentityMappings) find(ctx context.Context, conn *pgx.Conn, subject string) (string, error) {
	var id string
	err := conn.QueryRow(ctx, findBuyerIdentity, s.issuer, s.client, subject).Scan(&id)
	if core.NotFound(err) {
		return "", identity.ErrUnauthorized
	}

	return id, err
}
