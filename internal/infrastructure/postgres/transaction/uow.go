// Package transaction управляет транзакцией PostgreSQL и сроком её соединения.
package transaction

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

type activeTransaction interface {
	Failure(context.Context, error) error
	CommitNative(context.Context) error
	RollbackNative(context.Context) error
}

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

	err = execute(ctx, connection, func(ctx context.Context) error {
		return operation(ctx, connection)
	})
	if err != nil {
		return err
	}

	// Наблюдатели могут открыть следующую транзакцию даже при пуле из одного соединения.
	connection.Close(ctx)
	committed()

	return nil
}

func execute(
	ctx context.Context,
	connection activeTransaction,
	operation func(context.Context) error,
) (err error) {
	defer finishNative(ctx, connection.RollbackNative, &err)
	stop := context.AfterFunc(ctx, rollbackCancelledScope(ctx, connection.RollbackNative))
	defer stop()

	if err = operation(ctx); err != nil {
		return connection.Failure(ctx, err)
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return commit(ctx, connection.CommitNative)
}

// Активный сценарий может оставаться в пользовательском коде после отмены.
// Освобождаем его блокировки сразу, как раньше делал database/sql.
func rollbackCancelledScope(ctx context.Context, rollback func(context.Context) error) func() {
	return func() {
		guard := safego.Guard("откат отменённой транзакции", func() error {
			var err error
			finishNative(ctx, rollback, &err)
			return err
		})
		_ = guard()
	}
}

func commit(ctx context.Context, commit func(context.Context) error) error {
	err := commit(ctx)

	switch {
	case err == nil:
		return nil
	case errors.Is(err, pgx.ErrTxCommitRollback):
		// PostgreSQL прервал транзакцию после ошибки запроса внутри сценария.
		return fmt.Errorf("транзакция прервана базой и откатилась: %w", err)
	case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
		return err
	case ctx.Err() != nil && (errors.Is(err, pgx.ErrTxClosed) || errors.Is(err, sql.ErrConnDone)):
		// Отмена могла запустить откат между проверкой контекста и фиксацией.
		return ctx.Err()
	default:
		return core.ErrUnavailable.Wrap(err)
	}
}
