package transaction

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
)

const nativeRollbackTimeout = 5 * time.Second

// RunNative выполняет операцию в одной транзакции pgx. После возврата соединение доступно пулу.
func RunNative(
	ctx context.Context,
	source *core.ConnectionSource,
	operation func(context.Context, pgx.Tx) error,
) error {
	return source.WithNativeConnection(ctx, func(ctx context.Context, conn *pgx.Conn) error {
		return executeNative(ctx, conn, operation)
	})
}

func executeNative(ctx context.Context, conn *pgx.Conn, operation func(context.Context, pgx.Tx) error) (err error) {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("начало транзакции: %w", err)
	}
	defer finishNative(ctx, tx.Rollback, &err)

	if err = operation(ctx, tx); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("фиксация транзакции: %w", err)
	}
	return nil
}

func finishNative(ctx context.Context, rollback func(context.Context) error, err *error) {
	if ctx.Err() != nil {
		// Откат нужен и после отмены запроса. При отказе pgx закрывает соединение.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), nativeRollbackTimeout)
		defer cancel()
	}
	cause := rollback(ctx)
	if cause == nil || errors.Is(cause, pgx.ErrTxClosed) {
		return
	}
	cause = fmt.Errorf("откат транзакции: %w", cause)
	if *err != nil {
		*err = errors.Join(*err, cause)
		return
	}
	slog.ErrorContext(ctx, "Не удалось откатить транзакцию", "err", cause)
}
