//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

func TestOfferIndexWorkResumesAndFencesStaleWorkers(t *testing.T) {
	pool := testPool(t)
	uow := postgres.NewUnitOfWork(pool)
	ctx := context.Background()
	rollback := errors.New("страница откатилась")
	var initial, saved ports.IndexRebuildProgress
	save := func(ctx context.Context, tx ports.Tx) error {
		work := tx.OfferIndexWork()
		var err error
		initial, err = work.BeginRebuild(ctx, "gen-1")
		if err != nil {
			return err
		}
		if initial.After != (ports.OfferKey{}) || initial.Indexed != 0 || initial.Skipped != 0 {
			return fmt.Errorf("после отката курсор продвинулся: %+v", initial)
		}
		saved = initial
		saved.After = ports.OfferKey{TenantID: "t1", ProductID: "p2"}
		saved.Indexed, saved.Skipped = 1, 1
		return work.SaveRebuild(ctx, initial, saved)
	}
	err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		if err := save(ctx, tx); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if err := uow.Do(ctx, save); err != nil {
		t.Fatal(err)
	}

	replica := postgres.NewUnitOfWork(pool)
	err = replica.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		work := tx.OfferIndexWork()
		resumed, err := work.BeginRebuild(ctx, saved.Generation)
		if err != nil || resumed != saved {
			return fmt.Errorf("реплика потеряла прогресс: %+v: %w", resumed, err)
		}
		if err := work.SaveRebuild(ctx, initial, saved); !errors.Is(err, ports.ErrOfferIndexProgressConflict) {
			return fmt.Errorf("старый владелец страницы: %w", err)
		}
		replacement, err := work.BeginRebuild(ctx, "gen-2")
		if err != nil || replacement.Generation != "gen-2" || replacement.After != (ports.OfferKey{}) ||
			replacement.Indexed != 0 || replacement.Skipped != 0 {
			return fmt.Errorf("курсор другого поколения: %+v: %w", replacement, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	err = replica.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		work := tx.OfferIndexWork()
		current, version, err := work.TenantProgress(ctx, "t1")
		if err != nil || version != 0 || !current.Complete {
			return fmt.Errorf("новый курсор магазина: %+v, версия %d: %w", current, version, err)
		}
		current.Target, current.After, current.Complete = 2, "p2", false
		if err := work.SaveTenant(ctx, "t1", current); err != nil {
			return err
		}
		if err := work.SaveTenant(ctx, "t1", current); !errors.Is(err, ports.ErrOfferIndexProgressConflict) {
			return fmt.Errorf("старый владелец страницы магазина: %w", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestOfferIndexJournalCoalescesCommittedKeysAndSeals(t *testing.T) {
	pool := testPool(t)
	uow := postgres.NewUnitOfWork(pool)
	ctx := context.Background()
	const generation = "gen-journal"
	if err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		_, err := tx.OfferIndexWork().BeginRebuild(ctx, generation)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
			return tx.Outbox().Enqueue(ctx, appcatalog.SyncOfferTask("t1", "p1", at(0)))
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		// Задачи вне индекса не меняют журнал.
		return tx.Outbox().Enqueue(ctx, ports.StoreCardTask("t1", at(0)))
	}); err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("откат изменения")
	if err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		if err := tx.Outbox().Enqueue(ctx, appcatalog.SyncOfferTask("t1", "p2", at(0))); err != nil {
			return err
		}
		return rollback
	}); !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	sealTestOfferIndexJournal(ctx, t, uow, generation)
	assertSealedJournalDoesNotBlockWrites(ctx, t, pool, uow)
	if err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		work := tx.OfferIndexWork()
		key := ports.OfferKey{TenantID: "t1", ProductID: "p1"}
		staleKeys := []ports.OfferKey{key}
		if err := work.AcknowledgeJournal(ctx, "старое-поколение", ports.JournalMain, staleKeys); err != nil {
			return err
		}
		keys, err := work.Journal(ctx, generation, ports.JournalMain, 10)
		if err != nil || len(keys) != 1 || keys[0] != key {
			return fmt.Errorf("журнал после склейки, отката и закрытия: %v, %w", keys, err)
		}
		return work.AcknowledgeJournal(ctx, generation, ports.JournalMain, keys)
	}); err != nil {
		t.Fatal(err)
	}
}

func sealTestOfferIndexJournal(ctx context.Context, t *testing.T, uow ports.UnitOfWork, generation string) {
	t.Helper()
	if err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		work := tx.OfferIndexWork()
		progress, err := work.BeginRebuild(ctx, generation)
		if err != nil {
			return err
		}
		complete := progress
		complete.Complete = true
		if err := work.SaveRebuild(ctx, progress, complete); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return tx.OfferIndexWork().SealRebuild(ctx, generation)
	}); err != nil {
		t.Fatal(err)
	}
}

func assertSealedJournalDoesNotBlockWrites(
	ctx context.Context, t *testing.T, pool *pgxpool.Pool, uow ports.UnitOfWork,
) {
	t.Helper()
	lock, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(ctx) }()
	if _, err := lock.Exec(ctx, `SELECT pg_advisory_xact_lock(48271, 83)`); err != nil {
		t.Fatal(err)
	}
	writeCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := uow.Do(writeCtx, func(ctx context.Context, tx ports.Tx) error {
		return tx.Outbox().Enqueue(ctx, appcatalog.SyncOfferTask("t1", "p3", at(0)))
	}); err != nil {
		t.Fatalf("закрытый журнал ждёт advisory lock: %v", err)
	}
	t.Log("запись прошла при захваченном advisory lock и закрытом журнале")
}

func TestOfferIndexJournalOpeningWaitsForWriters(t *testing.T) {
	pool := testPool(t)
	uow := postgres.NewUnitOfWork(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	const generation = "gen-opening"
	written, allowCommit := make(chan struct{}), make(chan struct{})
	before := runJournalTransaction(ctx, uow, func(ctx context.Context, tx ports.Tx) error {
		if err := tx.Outbox().Enqueue(ctx, appcatalog.SyncOfferTask("t1", "before", at(0))); err != nil {
			return err
		}
		close(written)
		select {
		case <-allowCommit:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	select {
	case <-written:
	case err := <-before:
		t.Fatalf("первая запись завершилась до барьера: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	open := runJournalTransaction(ctx, uow, func(ctx context.Context, tx ports.Tx) error {
		_, err := tx.OfferIndexWork().BeginRebuild(ctx, generation)
		return err
	})
	waitForOutboxLock(ctx, t, pool, "ShareRowExclusiveLock")
	after := runJournalTransaction(ctx, uow, func(ctx context.Context, tx ports.Tx) error {
		return tx.Outbox().Enqueue(ctx, appcatalog.SyncOfferTask("t1", "after", at(0)))
	})
	waitForOutboxLock(ctx, t, pool, "RowExclusiveLock")
	close(allowCommit)
	for _, done := range []<-chan error{before, open, after} {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	assertOpenedJournal(ctx, t, pool, uow, generation)
}

func runJournalTransaction(
	ctx context.Context, uow ports.UnitOfWork, action func(context.Context, ports.Tx) error,
) <-chan error {
	done := make(chan error, 1)
	safego.Run("транзакция журнала", func() error { return uow.Do(ctx, action) }, func(err error) { done <- err })
	return done
}

func waitForOutboxLock(ctx context.Context, t *testing.T, pool *pgxpool.Pool, mode string) {
	t.Helper()
	const pending = `SELECT EXISTS (
		SELECT FROM pg_locks WHERE relation = 'outbox'::regclass AND mode = $1 AND NOT granted
	)`
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		var waiting bool
		if err := pool.QueryRow(ctx, pending, mode).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			t.Logf("outbox ожидает %s", mode)
			return
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatalf("outbox не дождался %s: %v", mode, ctx.Err())
		}
	}
}

func assertOpenedJournal(
	ctx context.Context, t *testing.T, pool *pgxpool.Pool, uow ports.UnitOfWork, generation string,
) {
	t.Helper()
	var committed int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM outbox`).Scan(&committed); err != nil || committed != 2 {
		t.Fatalf("записей в outbox: %d, ожидалось 2: %v", committed, err)
	}
	want := []ports.OfferKey{{TenantID: "t1", ProductID: "after"}}
	err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		keys, err := tx.OfferIndexWork().Journal(ctx, generation, ports.JournalMain, 10)
		if err != nil || !slices.Equal(keys, want) {
			return fmt.Errorf("записи открытого журнала: %v, ожидалось %v: %w", keys, want, err)
		}
		t.Logf("записей в outbox: %d, в открытом журнале: %d", committed, len(keys))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
