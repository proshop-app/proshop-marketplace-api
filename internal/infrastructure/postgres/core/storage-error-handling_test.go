package core_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

type rollbackConnector struct {
	driver.Connector
	tx *failingRollback
}

type rollbackConnection struct {
	driver.Conn
	tx *failingRollback
}

type failingRollback struct {
	cause error
	calls int
}

// Connect выдаёт подставное соединение для проверки отката.
func (c rollbackConnector) Connect(context.Context) (driver.Conn, error) {
	return rollbackConnection{tx: c.tx}, nil
}

// Close закрывает подставное соединение.
func (rollbackConnection) Close() error { return nil }

// Begin возвращает транзакцию с заданным результатом отката.
func (c rollbackConnection) Begin() (driver.Tx, error) { return c.tx, nil }

// Commit завершает подставную транзакцию.
func (*failingRollback) Commit() error { return nil }

// Rollback возвращает ошибку отката и считает вызовы.
func (tx *failingRollback) Rollback() error {
	tx.calls++
	return tx.cause
}

// TestStorageErrorHandling проверяет сохранение конфликта и причины отказа отката.
func TestStorageErrorHandling(t *testing.T) {
	cause := errors.New("потеря соединения при откате")
	rollback := &failingRollback{cause: cause}
	db := sql.OpenDB(rollbackConnector{tx: rollback})
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	uow := postgres.NewUnitOfWorkByClass(core.NewTestPools(db), nil)
	primary := checkout.ErrConflict
	err := uow.Do(context.Background(), func(context.Context, ports.Tx) error {
		return primary
	})
	if rollback.calls != 1 || !errors.Is(err, primary) || errs.CodeOf(err) != errs.Conflict {
		t.Fatalf("откатов %d, исходный конфликт %v", rollback.calls, err)
	}
	if !errors.Is(err, cause) {
		t.Fatalf("в результате потеряна причина отката: %v", err)
	}
}
