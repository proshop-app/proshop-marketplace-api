package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	buyerByPhone = `
		SELECT id, phone, created_at FROM buyers WHERE phone = $1 LIMIT 1`
	buyerByID = `
		SELECT id, phone, created_at FROM buyers WHERE id = $1 LIMIT 1`
	insertBuyer = `
		INSERT INTO buyers (id, phone, created_at) VALUES ($1, $2, $3)`

	challengeByID = `
		SELECT ` + challengeColumns + ` FROM phone_challenges WHERE id = $1 LIMIT 1`
	challengeByProviderRef = `
		SELECT ` + challengeColumns + ` FROM phone_challenges WHERE provider_ref = $1 LIMIT 1`
	challengeColumns = `
		id, phone, provider_ref, call_phone, call_phone_pretty, status, checks,
		last_checked_at, expires_at, created_at, updated_at, version`
	insertChallenge = `
		INSERT INTO phone_challenges (` + challengeColumns + `)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`
	updateChallenge = `
		UPDATE phone_challenges
		SET status = $4,
			checks = $5,
			last_checked_at = $6,
			updated_at = $7,
			version = $8
		WHERE id = $1 AND status = $2 AND version = $3`
)

// Buyers хранит покупателей в PostgreSQL.
type Buyers struct {
	connection *core.Connection
}

// Challenges хранит проверки входа в PostgreSQL.
type Challenges struct {
	connection *core.Connection
}

// FindByPhone находит покупателя по телефону.
func (r *Buyers) FindByPhone(ctx context.Context, phone buyer.Phone) (buyer.Buyer, error) {
	return r.one(ctx, buyerByPhone, string(phone))
}

// Get читает покупателя по идентификатору.
func (r *Buyers) Get(ctx context.Context, id ids.UUID) (buyer.Buyer, error) {
	return r.one(ctx, buyerByID, string(id))
}

// Add заводит покупателя с отметкой времени, заданной доменом.
func (r *Buyers) Add(ctx context.Context, b buyer.Buyer) error {
	_, err := r.connection.ExecNative(ctx, insertBuyer, string(b.ID), string(b.Phone), b.CreatedAt)
	switch {
	case core.IsUnique(err, "buyers_phone_key"):
		return buyer.ErrExists
	case err != nil:
		return fmt.Errorf("новый покупатель: %w", err)
	default:
		return nil
	}
}

func (r *Buyers) one(ctx context.Context, query, arg string) (buyer.Buyer, error) {
	var result buyer.Buyer
	err := r.connection.ScanNative(ctx, query, []any{arg}, &result.ID, &result.Phone, &result.CreatedAt)
	if core.NotFound(err) {
		return buyer.Buyer{}, buyer.ErrNotFound
	}
	if err != nil {
		return buyer.Buyer{}, fmt.Errorf("покупатель: %w", err)
	}
	return result, nil
}

// Get читает проверку по идентификатору.
func (r *Challenges) Get(ctx context.Context, id ids.UUID) (*buyer.Challenge, error) {
	return r.one(ctx, challengeByID, string(id))
}

// FindByProviderRef читает проверку по идентификатору шлюза.
func (r *Challenges) FindByProviderRef(ctx context.Context, ref string) (*buyer.Challenge, error) {
	return r.one(ctx, challengeByProviderRef, ref)
}

// Add сохраняет новую проверку со всеми полями её состояния.
func (r *Challenges) Add(ctx context.Context, c *buyer.Challenge) error {
	state := c.State()
	_, err := r.connection.ExecNative(
		ctx,
		insertChallenge,
		string(state.ID),
		string(state.Phone),
		state.ProviderRef,
		state.CallPhone,
		state.CallPhonePretty,
		string(state.Status),
		state.Checks,
		core.NullTime(state.LastCheckedAt),
		state.ExpiresAt,
		state.CreatedAt,
		state.UpdatedAt,
		state.Version,
	)
	if err != nil {
		return fmt.Errorf("новая проверка входа: %w", err)
	}
	c.MarkSaved()

	return nil
}

// Update сохраняет условно по исходным статусу и версии.
func (r *Challenges) Update(ctx context.Context, c *buyer.Challenge) error {
	state := c.State()
	status, version := c.Origin()
	affected, err := r.connection.ExecNative(
		ctx,
		updateChallenge,
		string(state.ID),
		string(status),
		version,
		string(state.Status),
		state.Checks,
		core.NullTime(state.LastCheckedAt),
		state.UpdatedAt,
		state.Version,
	)
	if err != nil {
		return fmt.Errorf("проверка входа %s: %w", state.ID, err)
	}
	if affected == 0 {
		return buyer.ErrChallengeConflict
	}
	c.MarkSaved()

	return nil
}

func (r *Challenges) one(ctx context.Context, query, arg string) (*buyer.Challenge, error) {
	var state buyer.ChallengeState
	var checkedAt *time.Time
	err := r.connection.ScanNative(
		ctx,
		query,
		[]any{arg},
		&state.ID,
		&state.Phone,
		&state.ProviderRef,
		&state.CallPhone,
		&state.CallPhonePretty,
		&state.Status,
		&state.Checks,
		&checkedAt,
		&state.ExpiresAt,
		&state.CreatedAt,
		&state.UpdatedAt,
		&state.Version,
	)
	if core.NotFound(err) {
		return nil, buyer.ErrChallengeNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("проверка входа: %w", err)
	}
	if checkedAt != nil {
		state.LastCheckedAt = *checkedAt
	}

	return buyer.RestoreChallenge(state), nil
}
