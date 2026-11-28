package postgres

import (
	"context"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
)

const (
	selectModerationDecision = `SELECT response FROM moderation_idempotency WHERE key_hash = $1 AND expires_at > $2`
	saveModerationDecision   = `INSERT INTO moderation_idempotency (key_hash, response, expires_at) VALUES ($1, $2, $3)
 ON CONFLICT (key_hash) DO UPDATE
 SET response = EXCLUDED.response,
     expires_at = EXCLUDED.expires_at`
)

// Cached сериализует повторы до проверки версии и удерживает блокировку до commit.
func (p *ModerationDecisions) Cached(
	ctx context.Context,
	key string,
	now time.Time,
) (moderation.CachedDecision, bool, error) {
	return readDecision[moderation.CachedDecision](ctx, p.db, selectModerationDecision, key, now)
}

// Cache сохраняется в той же транзакции, что переход, аудит и outbox.
func (p *ModerationDecisions) Cache(ctx context.Context, key string, decision moderation.CachedDecision) error {
	return saveDecision(ctx, p.db, saveModerationDecision, key, decision, decision.ExpiresAt)
}
