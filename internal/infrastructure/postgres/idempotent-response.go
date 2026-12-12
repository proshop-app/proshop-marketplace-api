package postgres

import (
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"

	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
)

const lockDecisionKey = `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`

// readDecision удерживает ключ до завершения транзакции. Условия срока действия задаёт запрос владельца.
func readDecision[T any](ctx context.Context, db *gorm.DB, query, key string, filter ...any) (T, bool, error) {
	var value T
	if _, err := core.ExecSQL(ctx, db, lockDecisionKey, key); err != nil {
		return value, false, err
	}
	var raw []byte
	args := append([]any{key}, filter...)
	err := core.RawSQL(ctx, db, query, args...).Row().Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return value, false, nil
	}
	if err != nil {
		return value, false, err
	}
	err = json.Unmarshal(raw, &value)
	return value, err == nil, err
}

func saveDecision[T any](ctx context.Context, db *gorm.DB, query, key string, value T, expiresAt time.Time) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = core.ExecSQL(ctx, db, query, key, raw, expiresAt)
	return err
}
