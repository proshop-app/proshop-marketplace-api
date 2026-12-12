package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
)

type nativeRowReader interface {
	QueryNative(context.Context, string, []any, func(core.Rows) error) error
}

type nativeStatement struct {
	text string
	args []any
}

func readNativeRows[T any](
	ctx context.Context,
	conn nativeRowReader,
	statement nativeStatement,
	read func(core.Rows) (T, error),
) (T, error) {
	var result T
	err := conn.QueryNative(ctx, statement.text, statement.args, func(rows core.Rows) error {
		var err error
		result, err = read(rows)
		return err
	})
	return result, err
}

func readNativeRow[T any](
	ctx context.Context,
	conn *core.Connection,
	statement nativeStatement,
	read func(rowScanner) (T, error),
) (T, error) {
	var result T
	err := conn.ReadNativeRow(ctx, statement.text, statement.args, func(row pgx.Row) error {
		var err error
		result, err = read(row)
		return err
	})
	return result, err
}
