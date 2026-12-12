package core

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Rows — строки открытого запроса. Соединение закроет их после чтения.
type Rows interface {
	// Next переходит к очередной строке.
	Next() bool
	// Scan заполняет значения колонок текущей строки.
	Scan(...any) error
}

// WithNativeConnection выполняет SQL на соединении выбранного класса в пределах его срока.
// Срок включает ожидание пула и все запросы операции.
func (s *ConnectionSource) WithNativeConnection(ctx context.Context, run func(context.Context, *pgx.Conn) error) error {
	pool := s.pools.route(ctx)
	ctx, cancel := context.WithTimeout(ctx, pool.budget.Transaction)
	defer cancel()

	connection, err := pool.pool.Acquire(ctx)
	if err != nil {
		return nativeFailure(err, nil)
	}
	defer connection.Release()

	conn := connection.Conn()
	err = run(ctx, conn)
	return nativeFailure(err, conn)
}

// WithNativeTransaction выполняет операцию pgx в уже открытой транзакции UnitOfWork.
// Строки запроса должны быть прочитаны и закрыты внутри run: это соединение использует и GORM.
func (c *Connection) WithNativeTransaction(ctx context.Context, run func(context.Context, *pgx.Conn) error) error {
	err := withNativeDriver(c.connection, errSQLFailure, func(conn *pgx.Conn) error {
		if err := c.scope.Err(); err != nil {
			return err
		}
		return nativeTransactionFailure(run(ctx, conn), conn)
	})
	if errors.Is(err, sql.ErrConnDone) {
		if cause := c.scope.Err(); cause != nil {
			return cause
		}
		return nativeFailure(err, nil)
	}

	return err
}

// ExecNative выполняет именованную команду в открытой транзакции и возвращает число изменённых строк.
func (c *Connection) ExecNative(ctx context.Context, query string, args ...any) (int64, error) {
	var affected int64
	err := c.WithNativeTransaction(ctx, func(ctx context.Context, _ *pgx.Conn) error {
		tag, err := c.tx.Exec(ctx, query, args...)
		affected = tag.RowsAffected()
		return err
	})
	return affected, err
}

// ScanNative читает одну строку в открытой транзакции.
func (c *Connection) ScanNative(ctx context.Context, query string, args []any, targets ...any) error {
	return c.WithNativeTransaction(ctx, func(ctx context.Context, _ *pgx.Conn) error {
		return c.tx.QueryRow(ctx, query, args...).Scan(targets...)
	})
}

// ReadInt64 читает число из строки запроса без параметров.
func (c *Connection) ReadInt64(ctx context.Context, query string) (int64, error) {
	var value int64
	err := c.ScanNative(ctx, query, nil, &value)
	return value, err
}

// ReadBytes читает значение колонки, сохраняя NULL как nil.
func (c *Connection) ReadBytes(ctx context.Context, query string) ([]byte, error) {
	var value []byte
	err := c.ScanNative(ctx, query, nil, &value)
	return value, err
}

// ReadNativeRow передаёт сканеру одну строку до возврата соединения.
func (c *Connection) ReadNativeRow(
	ctx context.Context,
	query string,
	args []any,
	read func(pgx.Row) error,
) error {
	return c.WithNativeTransaction(ctx, func(ctx context.Context, _ *pgx.Conn) error {
		return read(c.tx.QueryRow(ctx, query, args...))
	})
}

// QueryNative читает строки запроса в транзакции, удерживая соединение до их закрытия.
func (c *Connection) QueryNative(
	ctx context.Context,
	query string,
	args []any,
	read func(Rows) error,
) error {
	return c.WithNativeTransaction(ctx, func(ctx context.Context, _ *pgx.Conn) (err error) {
		rows, err := c.tx.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer func() {
			rows.Close()
			if cause := rows.Err(); cause != nil && !errors.Is(err, cause) {
				KeepRowsCloseError(&err, cause)
			}
		}()

		return read(rows)
	})
}

// SendBatchNative выполняет пачку в транзакции текущего UnitOfWork.
func (c *Connection) SendBatchNative(ctx context.Context, batch *pgx.Batch, read func(pgx.BatchResults) error) error {
	return c.WithNativeTransaction(ctx, func(ctx context.Context, _ *pgx.Conn) error {
		return SendNativeBatch(ctx, c.tx, batch, read)
	})
}

// CommitNative фиксирует изменения обоих способов доступа на одном соединении.
func (c *Connection) CommitNative(ctx context.Context) error {
	return withNativeDriver(c.connection, errSQLFailure, func(_ *pgx.Conn) error {
		return c.tx.Commit(ctx)
	})
}

// RollbackNative откатывает транзакцию до возврата соединения в пул.
func (c *Connection) RollbackNative(ctx context.Context) error {
	err := withNativeDriver(c.connection, errSQLFailure, func(_ *pgx.Conn) error {
		return c.tx.Rollback(ctx)
	})
	if errors.Is(err, sql.ErrConnDone) && c.scope.Err() != nil {
		return pgx.ErrTxClosed
	}
	return err
}

// SendNativeBatch выполняет пачку в транзакции pgx и закрывает её до следующего SQL или отката.
func SendNativeBatch(ctx context.Context, tx pgx.Tx, batch *pgx.Batch, consume func(pgx.BatchResults) error) error {
	return consumeBatch(ctx, tx.SendBatch(ctx, batch), consume)
}
