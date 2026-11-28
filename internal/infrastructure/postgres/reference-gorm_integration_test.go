//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/random"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	lockReferenceBatchEntry  = `SELECT id FROM reference.entries WHERE id = $1 FOR UPDATE`
	selectReferenceBatchWait = `
		SELECT EXISTS (
			SELECT 1
			FROM pg_stat_activity
			WHERE datname = current_database() AND application_name = $1 AND wait_event_type = 'Lock'
		)`
	selectReferenceBatchInbox = `SELECT count(*) FROM processed_events WHERE id = $1`
	referenceBatchApplication = "reference_gorm_cancel"
	referenceBatchEvent       = "reference-cancel:0:1"
)

var errReferenceBatchTrace = errors.New("паника трассировщика native-пачки")

type referenceBatchPanicTrace struct {
	panicked atomic.Bool
}

type referenceBatchPanicResult struct {
	recovered any
	err       error
}

type referenceBatchOrderTrace struct {
	queries []string
	batches [][]string
}

// Отмена приходит при активной native-пачке: database/sql одновременно пытается
// откатить *sql.Tx. Пачка и автоматический rollback должны пользоваться соединением последовательно.
func TestReferenceGORMCancelDuringBatchRollsBackAndReleasesConnection(t *testing.T) {
	service, observer, _ := referenceService(t)
	created := createReference(t, service, "Запись", reference.StatusCandidate)
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()

	config := observer.Config()
	config.MaxConns = 1
	config.ConnConfig.RuntimeParams["application_name"] = referenceBatchApplication
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	uow := postgres.NewUnitOfWork(pool)

	var entry *reference.Entry
	err = uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		var err error
		entry, err = tx.Reference().Entry(ctx, referenceDict, created.Entry.ID)

		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	entry.Meet(time.Now())

	blocker, err := observer.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = blocker.Rollback(context.Background())
	}()

	var locked string
	if err := blocker.QueryRow(ctx, lockReferenceBatchEntry, string(entry.ID())).Scan(&locked); err != nil {
		t.Fatal(err)
	}

	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var observed atomic.Bool
	finished := make(chan error, 1)
	go func() {
		finished <- uow.Do(workerCtx, func(ctx context.Context, tx ports.Tx) error {
			tx.AfterCommit(func() {
				observed.Store(true)
			})
			if _, err := tx.Inbox().MarkProcessed(ctx, referenceBatchEvent, time.Now()); err != nil {
				return err
			}

			return tx.Reference().Save(ctx, []*reference.Entry{entry}, nil)
		})
	}()

	// Ждём реальную блокировку на сервере, а не предполагаем, что горутина уже начала пачку.
	poll := time.NewTicker(5 * time.Millisecond)
	defer poll.Stop()
	waiting := false
	for !waiting {
		err := observer.QueryRow(ctx, selectReferenceBatchWait, referenceBatchApplication).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}

		select {
		case err := <-finished:
			t.Fatalf("пачка завершилась до блокировки: %v", err)
		case <-ctx.Done():
			t.Fatal("пачка не дошла до заблокированной строки")
		case <-poll.C:
		}
	}

	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("отмена пачки сохраняет причину: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("отмена пачки зависла на совместном соединении GORM и pgx")
	}

	if observed.Load() {
		t.Fatal("AfterCommit вызван после отмены пачки")
	}
	if entry.Origin().Version != created.Entry.Version {
		t.Fatal("отменённая пачка отметила агрегат сохранённым")
	}
	if err := blocker.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	// Пул из одного соединения должен обслужить следующую транзакцию; запись
	// агрегата и отметка inbox предыдущего сценария должны быть целиком отменены.
	err = uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		stored, err := tx.Reference().Entry(ctx, referenceDict, created.Entry.ID)
		if err != nil {
			return err
		}
		state := stored.State()
		if state.Version != created.Entry.Version || state.Occurrences != created.Entry.Occurrences {
			t.Errorf("отменённая пачка изменила запись: %+v", state)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("следующая транзакция на том же пуле: %v", err)
	}
	if acquired := pool.Stat().AcquiredConns(); acquired != 0 {
		t.Fatalf("пачка и следующая транзакция удерживают соединения: %d", acquired)
	}
	var processed int
	if err := observer.QueryRow(ctx, selectReferenceBatchInbox, referenceBatchEvent).Scan(&processed); err != nil {
		t.Fatal(err)
	}
	if processed != 0 {
		t.Fatal("отмена native-пачки оставила отметку inbox")
	}
}

// Panic внутри Raw нельзя пропускать в database/sql: его попытка закрыть
// sql.Conn ждала бы незавершённую sql.Tx, а UnitOfWork ещё не мог бы начать rollback.
func TestReferenceGORMBatchPanicRollsBackWithoutDeadlock(t *testing.T) {
	service, observer, _ := referenceService(t)
	created := createReference(t, service, "Запись", reference.StatusCandidate)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	trace := &referenceBatchPanicTrace{}
	config := observer.Config()
	config.MaxConns = 1
	config.ConnConfig.Tracer = trace
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		closed := make(chan struct{})
		go func() {
			pool.Close()
			close(closed)
		}()
		select {
		case <-closed:
		case <-time.After(time.Second):
			t.Error("пул удерживает соединение после паники пачки")
		}
	})
	uow := postgres.NewUnitOfWork(pool)

	var entry *reference.Entry
	err = uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		var err error
		entry, err = tx.Reference().Entry(ctx, referenceDict, created.Entry.ID)

		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	entry.Meet(time.Now())

	var observed atomic.Bool
	finished := make(chan referenceBatchPanicResult, 1)
	go func() {
		result := referenceBatchPanicResult{}
		defer func() {
			result.recovered = recover()
			finished <- result
		}()
		result.err = uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
			tx.AfterCommit(func() {
				observed.Store(true)
			})
			if _, err := tx.Inbox().MarkProcessed(ctx, referenceBatchEvent, time.Now()); err != nil {
				return err
			}

			return tx.Reference().Save(ctx, []*reference.Entry{entry}, nil)
		})
	}()

	select {
	case result := <-finished:
		recovered, ok := result.recovered.(error)
		if !ok || !errors.Is(recovered, errReferenceBatchTrace) || result.err != nil {
			t.Fatalf("паника пачки не сохранилась: recovered=%v, err=%v", result.recovered, result.err)
		}
	case <-ctx.Done():
		t.Fatal("паника внутри sql.Conn.Raw заблокировала rollback транзакции")
	}

	if observed.Load() {
		t.Fatal("AfterCommit вызван после паники пачки")
	}
	if entry.Origin().Version != created.Entry.Version {
		t.Fatal("пачка с паникой отметила агрегат сохранённым")
	}
	var processed int
	if err := observer.QueryRow(ctx, selectReferenceBatchInbox, referenceBatchEvent).Scan(&processed); err != nil {
		t.Fatal(err)
	}
	if processed != 0 {
		t.Fatal("паника пачки оставила отметку inbox")
	}

	// Повторяем ту же пачку на пуле с одним соединением: первая транзакция
	// должна откатиться, а паника трассировщика не должна отравить следующую.
	err = uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		stored, err := tx.Reference().Entry(ctx, referenceDict, created.Entry.ID)
		if err != nil {
			return err
		}
		if state := stored.State(); state.Version != created.Entry.Version {
			t.Errorf("пачка с паникой изменила версию записи: %d", state.Version)
		}

		return tx.Reference().Save(ctx, []*reference.Entry{entry}, nil)
	})
	if err != nil {
		t.Fatalf("повторная пачка после паники: %v", err)
	}
	if acquired := pool.Stat().AcquiredConns(); acquired != 0 {
		t.Fatalf("пачка с паникой удерживает соединения: %d", acquired)
	}
}

func (*referenceBatchPanicTrace) TraceQueryStart(
	ctx context.Context,
	_ *pgx.Conn,
	_ pgx.TraceQueryStartData,
) context.Context {
	return ctx
}

func (*referenceBatchPanicTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (trace *referenceBatchPanicTrace) TraceBatchStart(
	ctx context.Context,
	_ *pgx.Conn,
	_ pgx.TraceBatchStartData,
) context.Context {
	if trace.panicked.CompareAndSwap(false, true) {
		panic(errReferenceBatchTrace)
	}

	return ctx
}

func (*referenceBatchPanicTrace) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {
}

func (*referenceBatchPanicTrace) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData) {}

func TestReferenceSaveBatchOrder(t *testing.T) {
	service, observer, _ := referenceService(t)
	source := createReference(t, service, "Одна", reference.StatusConfirmed, "Первая")
	target := createReference(t, service, "Другая", reference.StatusConfirmed)
	removed := createReference(t, service, "Лишняя", reference.StatusCandidate)
	ctx := context.Background()
	trace := &referenceBatchOrderTrace{}
	config := observer.Config()
	config.ConnConfig.Tracer = trace
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	err = postgres.NewUnitOfWork(pool).Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		repo := tx.Reference()
		dict, err := repo.LockDictionary(ctx, referenceDict)
		if err != nil {
			return err
		}
		saved, deleted, err := referenceBatchMerge(ctx, repo, dict, source.Entry.ID, target.Entry.ID, removed.Entry.ID)
		if err != nil {
			return err
		}
		trace.queries = nil
		if err := repo.Save(ctx, nil, nil); err != nil {
			return err
		}
		if len(trace.queries) != 0 || len(trace.batches) != 0 {
			t.Fatalf("пустое изменение обратилось к базе: %v %v", trace.queries, trace.batches)
		}
		if err := repo.Save(ctx, saved, deleted); err != nil {
			return err
		}
		want := []string{
			"DELETE FROM reference.entries",
			"DELETE FROM reference.aliases",
			"DELETE FROM reference.aliases",
			"UPDATE reference.entries SET",
			"UPDATE reference.entries SET",
			"INSERT INTO reference.aliases",
			"INSERT INTO reference.aliases",
		}
		if len(trace.queries) != 0 || len(trace.batches) != 1 || !slices.Equal(trace.batches[0], want) {
			t.Fatalf("ожидалась одна пачка в заданном порядке: запросы %v, пачки %v", trace.queries, trace.batches)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func referenceBatchMerge(
	ctx context.Context,
	repo reference.Repository,
	dict *reference.Dictionary,
	source, target, removed ids.UUID,
) ([]*reference.Entry, []*reference.Entry, error) {
	entries := make(map[ids.UUID]*reference.Entry, 3)
	for _, id := range []ids.UUID{source, target, removed} {
		entry, err := repo.Entry(ctx, dict.Code(), id)
		if err != nil {
			return nil, nil, err
		}
		entries[id] = entry
	}
	now := time.Now()
	if _, err := entries[source].MergeInto(dict, entries[target], now); err != nil {
		return nil, nil, err
	}
	entries[source].Bump(now)
	entries[target].Bump(now)

	return []*reference.Entry{entries[source], entries[target]}, []*reference.Entry{entries[removed]}, nil
}

func TestReferenceSaveKeepsConflictCause(t *testing.T) {
	service, pool, _ := referenceService(t)
	stored := createReference(t, service, "Запись", reference.StatusCandidate)
	gen := random.IDs{}
	uow := postgres.NewUnitOfWork(pool)
	for _, check := range []struct {
		name string
		id   ids.UUID
		want error
	}{
		{name: "Запись", id: gen.NewUUID(), want: reference.ErrKeyTaken},
		{name: "Другая", id: stored.Entry.ID, want: reference.ErrEntryChanged},
	} {
		err := uow.Do(context.Background(), func(ctx context.Context, tx ports.Tx) error {
			repo := tx.Reference()
			dict, err := repo.LockDictionary(ctx, referenceDict)
			if err != nil {
				return err
			}
			now := time.Now()
			input := reference.NewEntryInput{
				ID:               check.id,
				CanonicalAliasID: gen.NewUUID(),
				Name:             check.name,
				Status:           reference.StatusCandidate,
				Source:           reference.SourceOperator,
			}
			entry, err := reference.NewEntry(dict, input, now)
			if err != nil {
				return err
			}
			entry.Touch(stored.Revision, now)

			return repo.Save(ctx, []*reference.Entry{entry}, nil)
		})
		var cause *pgconn.PgError
		if !errors.Is(err, check.want) || !errors.As(err, &cause) || cause.Code != "23505" {
			t.Fatalf("ожидался конфликт %v с причиной PostgreSQL: %v", check.want, err)
		}
	}
}

func (trace *referenceBatchOrderTrace) TraceQueryStart(
	ctx context.Context,
	_ *pgx.Conn,
	data pgx.TraceQueryStartData,
) context.Context {
	trace.queries = append(trace.queries, data.SQL)
	return ctx
}

func (*referenceBatchOrderTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (trace *referenceBatchOrderTrace) TraceBatchStart(
	ctx context.Context,
	_ *pgx.Conn,
	data pgx.TraceBatchStartData,
) context.Context {
	operations := make([]string, 0, data.Batch.Len())
	for _, command := range data.Batch.QueuedQueries {
		parts := strings.Fields(command.SQL)
		operations = append(operations, strings.Join(parts[:min(3, len(parts))], " "))
	}
	trace.batches = append(trace.batches, operations)
	return ctx
}

func (*referenceBatchOrderTrace) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {
}

func (*referenceBatchOrderTrace) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData) {}
