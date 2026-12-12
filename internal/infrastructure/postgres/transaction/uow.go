// Package transaction управляет транзакцией PostgreSQL и сроком её соединения.
package transaction

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"gorm.io/gorm"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
)

// Run выполняет операцию в одной транзакции и вызывает committed после возврата соединения в пул.
func Run(
	ctx context.Context,
	source *core.ConnectionSource,
	operation func(context.Context, *core.Connection) error,
	committed func(),
) error {
	connection, ctx, cancel, err := source.Begin(ctx)
	if err != nil {
		return core.ErrUnavailable.Wrap(err)
	}
	defer cancel()
	defer connection.Close(ctx)

	if err := execute(ctx, connection, operation); err != nil {
		return err
	}

	// Наблюдатели могут открыть следующую транзакцию даже при пуле из одного соединения.
	connection.Close(ctx)
	committed()

	return nil
}

func execute(
	ctx context.Context,
	connection *core.Connection,
	operation func(context.Context, *core.Connection) error,
) (err error) {
	db := connection.ORM()
	defer func() {
		if recovered := recover(); recovered != nil {
			if rollbackErr := rollback(db); rollbackErr != nil {
				slog.ErrorContext(ctx, "Не удалось откатить транзакцию после паники", "err", rollbackErr)
			}
			panic(recovered)
		}
		if err != nil {
			if rollbackErr := rollback(db); rollbackErr != nil {
				err = errors.Join(err, rollbackErr)
			}
		}
	}()

	if err = operation(ctx, connection); err != nil {
		return connection.Failure(ctx, err)
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return commit(ctx, db)
}

func commit(ctx context.Context, db *gorm.DB) error {
	// Ошибка Commit остаётся в отдельной сессии ORM, чтобы Rollback вернул только свой результат.
	err := db.Session(&gorm.Session{}).Commit().Error

	switch {
	case err == nil:
		return nil
	case errors.Is(err, pgx.ErrTxCommitRollback):
		// PostgreSQL прервал транзакцию после ошибки запроса внутри сценария.
		return fmt.Errorf("транзакция прервана базой и откатилась: %w", err)
	case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, sql.ErrTxDone) && ctx.Err() != nil:
		// database/sql мог откатить отменённую транзакцию между проверкой и Commit.
		return ctx.Err()
	default:
		return core.ErrUnavailable.Wrap(err)
	}
}

func rollback(db *gorm.DB) error {
	if err := db.Rollback().Error; err != nil && !errors.Is(err, sql.ErrTxDone) {
		return fmt.Errorf("откат транзакции: %w", err)
	}
	return nil
}
