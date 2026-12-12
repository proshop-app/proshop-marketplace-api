// Package postgres — хранилище маркетплейса в PostgreSQL через GORM: миграции,
// UnitOfWork поверх транзакции и репозитории.
package postgres

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"gorm.io/gorm"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
)

const selectDeliveryMigrationReport = `SELECT tenant_id, previous_shop_enabled, previous_status
 FROM operator_delivery_migration_report ORDER BY tenant_id`

//go:embed migrations/*.sql
var migrations embed.FS

// Migrate применяет миграции из репозитория до последней версии.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	return runGoose(ctx, pool, migrationUp, func(provider *goose.Provider) error {
		results, err := provider.Up(ctx)
		if err != nil {
			return err
		}
		for _, result := range results {
			if result.Source.Version == 22 {
				return logDeliveryMigrationReport(ctx, pool)
			}
		}
		return nil
	})
}

// MigrationStatus — применённые и ожидающие миграции.
func MigrationStatus(ctx context.Context, pool *pgxpool.Pool) ([]*goose.MigrationStatus, error) {
	var statuses []*goose.MigrationStatus

	err := runGoose(ctx, pool, migrationRead, func(provider *goose.Provider) error {
		var err error
		statuses, err = provider.Status(ctx)

		return err
	})

	return statuses, err
}

// MigrateDown откатывает последнюю миграцию.
func MigrateDown(ctx context.Context, pool *pgxpool.Pool) error {
	return runGoose(ctx, pool, migrationDown, func(provider *goose.Provider) error {
		_, err := provider.Down(ctx)

		return err
	})
}

// MigrateDownTo откатывает миграции новее указанной версии, сохраняя её применённой.
func MigrateDownTo(ctx context.Context, pool *pgxpool.Pool, version int64) error {
	return runGoose(ctx, pool, migrationDown, func(provider *goose.Provider) error {
		_, err := provider.DownTo(ctx, version)

		return err
	})
}

func runGoose(
	ctx context.Context,
	pool *pgxpool.Pool,
	direction migrationDirection,
	run func(*goose.Provider) error,
) error {
	// закрытие *sql.DB поверх пула не закрывает сам пул
	db := stdlib.OpenDBFromPool(pool)
	defer func() {
		if err := db.Close(); err != nil {
			slog.ErrorContext(ctx, "Не удалось закрыть адаптер миграций", "err", err)
		}
	}()

	if err := db.PingContext(ctx); err != nil {
		return core.ErrUnavailable.Wrap(err)
	}

	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return fmt.Errorf("миграции: %w", err)
	}

	locker, err := migrationLocker(direction)
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("миграции: %w", err)
	}

	if err := run(provider); err != nil {
		return fmt.Errorf("миграции: %w", err)
	}

	return nil
}

// logDeliveryMigrationReport читает сохранённый отчёт после фиксации миграции.
func logDeliveryMigrationReport(ctx context.Context, pool *pgxpool.Pool) error {
	return core.NewConnectionSource(core.Single(pool)).WithConnection(ctx, readDeliveryMigrationReport)
}

func readDeliveryMigrationReport(ctx context.Context, db *gorm.DB) error {
	rows, err := core.RawSQL(ctx, db, selectDeliveryMigrationReport).Rows()
	if err != nil {
		return fmt.Errorf("отчёт миграции доставки: %w", err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			slog.ErrorContext(ctx, "Не удалось закрыть строки отчёта миграции", "err", err)
		}
	}()
	for rows.Next() {
		var tenant, status string
		var enabled bool
		if err := rows.Scan(&tenant, &enabled, &status); err != nil {
			return fmt.Errorf("участник отчёта миграции: %w", err)
		}
		slog.WarnContext(
			ctx,
			"миграция 22: участие выключено из-за непереносимых зон доставки",
			"tenantId",
			tenant,
			"previousShopEnabled",
			enabled,
			"previousStatus",
			status,
		)
	}
	return rows.Err()
}
