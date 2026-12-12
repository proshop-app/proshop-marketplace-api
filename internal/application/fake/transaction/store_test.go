package transaction_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

// TestStoreCommitsInboxAndOutboxTogether проверяет атомарность и порядок наблюдений.
func TestStoreCommitsInboxAndOutboxTogether(t *testing.T) {
	store := fake.NewStore()
	ctx := context.Background()
	now := time.Unix(1, 0)
	failure := errors.New("сбой транзакции")
	var observed []int

	write := func(writeErr error) func(context.Context, ports.Tx) error {
		return func(ctx context.Context, tx ports.Tx) error {
			marked, err := tx.Inbox().MarkProcessed(ctx, "event", now)
			if err != nil || !marked {
				t.Fatalf("пометка события: %v, %v", marked, err)
			}
			if err := tx.Outbox().Enqueue(ctx, ports.NewTask{Kind: "task", At: now}); err != nil {
				return err
			}
			tx.AfterCommit(func() { observed = append(observed, 1) })
			tx.AfterCommit(func() { observed = append(observed, 2) })
			return writeErr
		}
	}

	for _, stage := range []string{"операция", "фиксация"} {
		t.Run(stage, func(t *testing.T) {
			var writeErr error
			if stage == "операция" {
				writeErr = failure
			} else {
				store.FailCommit = failure
			}
			if err := store.Do(ctx, write(writeErr)); !errors.Is(err, failure) {
				t.Fatalf("ожидалась исходная ошибка, получено %v", err)
			}
			if store.Processed("event") || len(store.OutboxRows()) != 0 || len(observed) != 0 {
				t.Fatal("после ошибки данные и наблюдения должны откатиться")
			}
		})
	}

	store.FailCommit = nil
	if err := store.Do(ctx, write(nil)); err != nil {
		t.Fatal(err)
	}
	rows := store.OutboxRows()
	if !store.Processed("event") || len(rows) != 1 || rows[0].ID != 1 || rows[0].Kind != "task" {
		t.Fatalf("событие и задача должны сохраниться вместе: %+v", rows)
	}
	if !slices.Equal(observed, []int{1, 2}) {
		t.Fatalf("наблюдения должны выполниться по порядку после фиксации: %v", observed)
	}
}
