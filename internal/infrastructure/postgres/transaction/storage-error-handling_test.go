package transaction

import (
	"context"
	"errors"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

type failingRollback struct {
	cause error
	calls int
}

func (*failingRollback) Failure(_ context.Context, err error) error { return err }

func (*failingRollback) CommitNative(context.Context) error {
	panic("конфликт не должен фиксировать транзакцию")
}

func (tx *failingRollback) RollbackNative(context.Context) error {
	tx.calls++
	return tx.cause
}

// TestStorageErrorHandling проверяет сохранение конфликта и причины отказа отката.
func TestStorageErrorHandling(t *testing.T) {
	cause := errors.New("потеря соединения при откате")
	rollback := &failingRollback{cause: cause}
	primary := checkout.ErrConflict
	err := execute(context.Background(), rollback, func(context.Context) error { return primary })
	if rollback.calls != 1 || !errors.Is(err, primary) || errs.CodeOf(err) != errs.Conflict {
		t.Fatalf("откатов %d, исходный конфликт %v", rollback.calls, err)
	}
	if !errors.Is(err, cause) {
		t.Fatalf("в результате потеряна причина отката: %v", err)
	}
}
