package core

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jackc/pgx/v5"
)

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
	err := c.WithNativeTransaction(ctx, func(ctx context.Context, conn *pgx.Conn) error {
		tag, err := conn.Exec(ctx, query, args...)
		affected = tag.RowsAffected()
		return err
	})
	return affected, err
}

// ScanNative читает одну строку в открытой транзакции.
func (c *Connection) ScanNative(ctx context.Context, query string, args []any, targets ...any) error {
	return c.WithNativeTransaction(ctx, func(ctx context.Context, conn *pgx.Conn) error {
		return conn.QueryRow(ctx, query, args...).Scan(targets...)
	})
}

// SendNativeBatch выполняет пачку в транзакции pgx и закрывает её до следующего SQL или отката.
func SendNativeBatch(ctx context.Context, tx pgx.Tx, batch *pgx.Batch, consume func(pgx.BatchResults) error) error {
	return consumeBatch(ctx, tx.SendBatch(ctx, batch), consume)
}
