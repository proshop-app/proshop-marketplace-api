package postgres

import (
	"context"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

const (
	selectEventDecision = `SELECT response FROM operator_event_idempotency WHERE key_hash = $1 AND expires_at > $2`
	saveEventDecision   = `INSERT INTO operator_event_idempotency (key_hash, response, expires_at) VALUES ($1, $2, $3)
 ON CONFLICT (key_hash) DO UPDATE
 SET response = EXCLUDED.response,
     expires_at = EXCLUDED.expires_at`
)

// Decision сериализует повторы до проверки версии и удерживает блокировку до commit.
func (p *Parked) Decision(ctx context.Context, key string, now time.Time) (ports.EventDecision, bool, error) {
	return readDecision[ports.EventDecision](ctx, p.db, selectEventDecision, key, now)
}

// SaveDecision сохраняется в той же транзакции, что переход, аудит и outbox.
func (p *Parked) SaveDecision(ctx context.Context, key string, decision ports.EventDecision) error {
	return saveDecision(ctx, p.db, saveEventDecision, key, decision, decision.ExpiresAt)
}
