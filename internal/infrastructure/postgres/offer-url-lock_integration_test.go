//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	offerImportSize = 2000
	offerBatchCount = 4
	offerWaiters    = `SELECT count(*) FROM pg_locks
        WHERE database = (SELECT oid FROM pg_database WHERE datname = current_database())
            AND locktype = 'advisory' AND NOT granted`
)

func TestOfferURLImportDoesNotBlockMixedBatches(t *testing.T) {
	pool := testPool(t)
	uow := postgres.NewUnitOfWork(pool)
	projector := seedProjectionIntake(context.Background(), t, uow, pool, 0)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	importTx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = importTx.Rollback(context.Background()) }()
	products, urls := make([]string, offerImportSize), make([]string, offerImportSize)
	for n := range products {
		products[n] = fmt.Sprintf("import-%d", n)
		urls[n] = products[n]
	}
	if _, err := importTx.Exec(ctx, offerURLSeed, "t0", "Импорт", products, urls); err != nil {
		t.Fatal(err)
	}

	// Каждая пачка несёт 49 новых товаров магазина из импорта и один товар другого магазина.
	started := time.Now()
	finished := make(chan error, offerBatchCount)
	for n := range offerBatchCount {
		batch := mixedOfferURLBatch(n)
		go func() { finished <- projector.ApplyProducts(ctx, batch) }()
	}
	completed, waiting, err := observeOfferURLBatches(ctx, pool, finished)
	beforeCommit := time.Since(started)
	if err != nil {
		t.Fatal(err)
	}
	if err := importTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for n := completed; n < offerBatchCount; n++ {
		if err := <-finished; err != nil {
			t.Fatal(err)
		}
	}
	t.Logf(
		"import=%d batches=%dx%d completed_before_commit=%d peak_advisory_waiters=%d before_commit=%s total=%s",
		offerImportSize,
		offerBatchCount,
		intakeScaleBatch,
		completed,
		waiting,
		beforeCommit,
		time.Since(started),
	)
	if completed != offerBatchCount || waiting != 0 {
		t.Fatal("независимые адреса задержали пачки до фиксации импорта")
	}
}

func mixedOfferURLBatch(batch int) []appcatalog.ProductEvent {
	events := make([]appcatalog.ProductEvent, intakeScaleBatch)
	for n := range events {
		event := intakeScaleEvent(batch*intakeScaleBatch+n, 1, "mix-")
		event.Snapshot.TenantID = "t0"
		event.Snapshot.Card.URL = string(event.Snapshot.ProductID)
		events[n] = event
	}
	events[len(events)-1].Snapshot.TenantID = ids.TenantID(fmt.Sprintf("t%d", batch+1))
	return events
}

func observeOfferURLBatches(
	ctx context.Context, pool *pgxpool.Pool, finished <-chan error,
) (completed, peakWaiters int, err error) {
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	probe := time.NewTimer(time.Second)
	defer probe.Stop()
	for completed < offerBatchCount {
		select {
		case err := <-finished:
			if err != nil {
				return completed, peakWaiters, err
			}
			completed++
		case <-tick.C:
			var waiting int
			if err := pool.QueryRow(ctx, offerWaiters).Scan(&waiting); err != nil {
				return completed, peakWaiters, err
			}
			peakWaiters = max(peakWaiters, waiting)
		case <-probe.C:
			if peakWaiters > 0 {
				return completed, peakWaiters, nil
			}
		case <-ctx.Done():
			return completed, peakWaiters, ctx.Err()
		}
	}
	return completed, peakWaiters, nil
}
