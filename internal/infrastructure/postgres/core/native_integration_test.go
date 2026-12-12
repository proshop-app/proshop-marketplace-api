//go:build integration

package core_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/pgtest"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/transaction"
)

const (
	insertBatchLease = "INSERT INTO job_leases (name, holder, until) VALUES ('batch', 'worker', now())"
	countBatchLeases = "SELECT count(*) FROM job_leases WHERE name = 'batch'"
	blockBatch       = "SELECT pg_sleep(30)"
	batchSleeping    = `SELECT EXISTS (
		SELECT 1 FROM pg_stat_activity WHERE pid = $1 AND wait_event = 'PgSleep'
	)`
	benchBoundValue = "SELECT $1::integer"
)

// TestNativeBatchCancellation проверяет откат начатой пачки и возврат места в пуле размера 1.
func TestNativeBatchCancellation(t *testing.T) {
	observer := pgtest.Pool(t)
	pool, source := oneNativeConnection(t, observer.Config())
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	err := transaction.RunNative(ctx, source, func(ctx context.Context, tx pgx.Tx) error {
		batch := &pgx.Batch{}
		batch.Queue(insertBatchLease)
		batch.Queue(blockBatch)
		pid := tx.Conn().PgConn().PID()
		return core.SendNativeBatch(ctx, tx, batch, func(pgx.BatchResults) error {
			// PostgreSQL может удерживать ответ первой команды до завершения второй.
			if err := awaitBatchSleep(ctx, observer, pid); err != nil {
				return err
			}
			cancel()
			return nil // Отмену должна вернуть обработка оставшихся результатов в Close.
		})
	})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("отмена второй команды пачки: %v", err)
	}
	assertNativeBatchRolledBack(t, pool)
}

func awaitBatchSleep(ctx context.Context, observer *pgxpool.Pool, pid uint32) error {
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		var sleeping bool
		if err := observer.QueryRow(ctx, batchSleeping, pid).Scan(&sleeping); err != nil {
			return fmt.Errorf("проверка активной команды пачки: %w", err)
		}
		if sleeping {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("вторая команда пачки не началась: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

// TestNativeBatchPanic проверяет сохранение паники при закрытии пачки и откате.
func TestNativeBatchPanic(t *testing.T) {
	pool, source := oneNativeConnection(t, pgtest.Pool(t).Config())
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	cause := errors.New("паника после первой команды")
	runNativeBatchPanic(ctx, t, source, cause)
	assertNativeBatchRolledBack(t, pool)
}

func runNativeBatchPanic(ctx context.Context, t *testing.T, source *core.ConnectionSource, cause error) {
	t.Helper()
	defer func() {
		if recovered, ok := recover().(error); !ok || !errors.Is(recovered, cause) {
			t.Errorf("паника пачки: %v, ожидается %v", recovered, cause)
		}
	}()
	err := transaction.RunNative(ctx, source, func(ctx context.Context, tx pgx.Tx) error {
		batch := &pgx.Batch{}
		batch.Queue(insertBatchLease)
		batch.Queue(countBatchLeases)
		return core.SendNativeBatch(ctx, tx, batch, func(results pgx.BatchResults) error {
			if _, err := results.Exec(); err != nil {
				return err
			}
			panic(cause)
		})
	})
	t.Errorf("операция вернулась без паники: %v", err)
}

func oneNativeConnection(t *testing.T, config *pgxpool.Config) (*pgxpool.Pool, *core.ConnectionSource) {
	t.Helper()
	config.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, core.NewConnectionSource(core.Single(pool))
}

func assertNativeBatchRolledBack(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var count int
	if err := pool.QueryRow(ctx, countBatchLeases).Scan(&count); count != 0 || err != nil {
		t.Fatalf("повторный запрос из пула размера 1: записей %d, ошибка %v", count, err)
	}
	if acquired := pool.Stat().AcquiredConns(); acquired != 0 {
		t.Fatalf("после завершения пачки осталось занято соединений: %d", acquired)
	}
}

// BenchmarkRawSQL измеряет чтение одного значения с получением соединения.
func BenchmarkRawSQL(b *testing.B) {
	source := benchmarkNativeSource(b)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		err := source.WithNativeConnection(ctx, func(ctx context.Context, conn *pgx.Conn) error {
			var value int
			return conn.QueryRow(ctx, benchBoundValue, 42).Scan(&value)
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkExecSQL измеряет выполнение одной команды с получением соединения.
func BenchmarkExecSQL(b *testing.B) {
	source := benchmarkNativeSource(b)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		err := source.WithNativeConnection(ctx, func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, benchBoundValue, 42)
			return err
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}

func benchmarkNativeSource(b *testing.B) *core.ConnectionSource {
	b.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		url = pgtest.DefaultURL
	}
	ctx := context.Background()
	pool, err := core.Open(ctx, url, 1, core.Budget{Statement: 10 * time.Second, Transaction: 30 * time.Second})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(pool.Close)
	return core.NewConnectionSource(core.Single(pool))
}
