package core

import (
	"context"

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

// SendNativeBatch выполняет пачку в транзакции pgx и закрывает её до следующего SQL или отката.
func SendNativeBatch(ctx context.Context, tx pgx.Tx, batch *pgx.Batch, consume func(pgx.BatchResults) error) error {
	return consumeBatch(ctx, tx.SendBatch(ctx, batch), consume)
}
