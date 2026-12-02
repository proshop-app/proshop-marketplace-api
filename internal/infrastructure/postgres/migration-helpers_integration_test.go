//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const seedMigrationParticipantSQL = `INSERT INTO participants
    (tenant_id, slug, name, stage, enabled, awaiting_review, version, created_at, updated_at)
    VALUES ($1, $1, 'Магазин', 'candidate', false, true, 1, $2, $2)`

const migrationParticipantCardSQL = `SELECT version, store_card FROM participants WHERE tenant_id=$1`

// Фиксируем целевую версию, чтобы новые миграции не меняли условия проверки старой.
func migrateUpTo(ctx context.Context, pool *pgxpool.Pool, version int64) error {
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("migrations"))
	if err != nil {
		return err
	}
	_, err = provider.UpTo(ctx, version)
	return err
}

func seedMigrationParticipant(t *testing.T, pool *pgxpool.Pool, uow *postgres.UnitOfWork, tenant ids.TenantID) {
	t.Helper()
	seedTenant(t, uow, tenant, string(tenant), participant.TenantActive)
	if _, err := pool.Exec(context.Background(), seedMigrationParticipantSQL, string(tenant), at(0)); err != nil {
		t.Fatal(err)
	}
}

func readMigrationParticipantCard(t *testing.T, pool *pgxpool.Pool, tenant ids.TenantID) *participant.Participant {
	t.Helper()
	state := participant.State{TenantID: tenant, Stage: participant.StageCandidate}
	var card []byte
	if err := pool.QueryRow(context.Background(), migrationParticipantCardSQL, string(tenant)).
		Scan(&state.Version, &card); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(card, &state.StoreCard); err != nil {
		t.Fatal(err)
	}
	return participant.Restore(state)
}

func checkMigrationRejectsStaleCard(t *testing.T, pool *pgxpool.Pool, stale *participant.Participant) {
	t.Helper()
	ctx := context.Background()
	// Текущий репозиторий проверяем на текущей схеме.
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := stale.HideCard(participant.CardLogo, "Другая причина", at(1)); err != nil {
		t.Fatal(err)
	}
	err := postgres.NewUnitOfWork(pool).Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return tx.Participants().Update(ctx, stale)
	})
	if !errors.Is(err, participant.ErrConflict) {
		t.Fatalf("старый снимок перезаписал миграцию: %v", err)
	}
}
