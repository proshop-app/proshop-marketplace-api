//go:build integration

// Package pgtest — отдельная база PostgreSQL на тест для интеграционных
// проверок на compose. Собирается только с тегом integration.
package pgtest

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
)

// DefaultURL — база compose; переопределяется TEST_DATABASE_URL. Учётные данные
// локального compose, только для интеграционных тестов.
//
//nolint:gosec // не секрет: пароль локального compose
const DefaultURL = "postgres://marketplace:marketplace@localhost:25432/marketplace?sslmode=disable"

// Pool — новая база с миграциями с нуля; удаляется после теста.
func Pool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	ctx := context.Background()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		base = DefaultURL
	}

	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatalf("база для тестов: %v", err)
	}
	t.Cleanup(admin.Close)

	name := fmt.Sprintf("marketplace_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("создание базы: %v", err)
	}

	parsed, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	parsed.Path = "/" + name

	// Сроки фонового класса процесса: тестам репозиториев не нужны сроки покупателя.
	pool, err := core.Open(ctx, parsed.String(), 8, core.Budget{
		Statement:   10 * time.Second,
		Transaction: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("подключение: %v", err)
	}

	t.Cleanup(func() {
		pool.Close()
		if _, err := admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("удаление базы: %v", err)
		}
	})

	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("миграции: %v", err)
	}

	return pool
}
