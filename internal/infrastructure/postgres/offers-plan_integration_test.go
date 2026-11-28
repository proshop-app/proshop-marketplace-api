//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	offerPlanProductsPerTenant = 1000
	offerPlanSeedTimeout       = `SET statement_timeout = '5min'`
	offerPlanResetTimeout      = `RESET statement_timeout`
	offerPlanSeedTenants       = `
		INSERT INTO tenants (tenant_id, slug, status, event_at, version, updated_at)
		SELECT 't' || lpad(n::text, 6, '0'), 't' || lpad(n::text, 6, '0'), 'active', $2, 1, $2
		FROM generate_series(1, $1::integer) n`
	offerPlanSeedParticipants = `
		INSERT INTO participants (tenant_id, slug, name, stage, enabled, version, created_at, updated_at)
		SELECT tenant_id, slug, 'Магазин', 'connected', true, 1, $1, $1 FROM tenants`
	offerPlanSeedProducts = `
		INSERT INTO catalog_products (
			tenant_id,
			product_id,
			revision,
			deleted,
			card,
			price,
			base_price,
			available,
			projected_at,
			version,
			updated_at
		)
		SELECT tenant_id, 'p' || lpad(n::text, 6, '0'), 1, false,
			'{"name":"Товар","visible":true,"assets":[],"publication":{}}'::jsonb,
			100, 100, 1, $2, 1, $2
		FROM tenants CROSS JOIN generate_series(1, $1::integer) n`
	offerPlanSeedSignals = `
		INSERT INTO offers (tenant_id, product_id, available, stock_at, price, price_at, version, updated_at)
		SELECT tenant_id, product_id, 1, $1, 100, $1, 1, $1 FROM catalog_products`
	offerPlanSeedVerdicts = `
		INSERT INTO moderation_verdicts (
			tenant_id,
			product_id,
			revision,
			rules_revision,
			taxonomy_version,
			status,
			reasons,
			decided_by,
			version,
			updated_at
		)
		SELECT tenant_id, product_id, 1, 1, 1, 'allowed', '[]'::jsonb, 'rule', 1, $1
		FROM catalog_products WHERE right(product_id, 1) = '0'`
	offerPlanAnalyze = `ANALYZE tenants; ANALYZE participants; ANALYZE catalog_products;
		ANALYZE offers; ANALYZE moderation_verdicts`
	offerPlanEnvironment    = `SELECT version(), current_setting('shared_buffers'), current_setting('work_mem')`
	offerPlanJournalChanges = `INSERT INTO offer_index_journal (generation, tenant_id, product_id, epoch)
		VALUES ('gen-1', $1, 'p001000', 1), ('gen-1', $1, 'p000999', 1), ('gen-1', $1, 'p000990', 1)`
	offerPlanExplain = `EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) `
)

type offerPlanQueryTrace struct {
	journalSQL  string
	journalArgs []any
	batchSQL    string
	batchArgs   []any
}

type offerPlanResult struct {
	Plan struct {
		ActualRows int `json:"Actual Rows"`
	} `json:"Plan"`
}

func (trace *offerPlanQueryTrace) TraceQueryStart(
	ctx context.Context,
	_ *pgx.Conn,
	data pgx.TraceQueryStartData,
) context.Context {
	switch {
	case strings.Contains(data.SQL, "FROM offer_index_journal"):
		trace.journalSQL, trace.journalArgs = data.SQL, data.Args
	case strings.Contains(data.SQL, "WITH changed AS MATERIALIZED"):
		trace.batchSQL, trace.batchArgs = data.SQL, data.Args
	}
	return ctx
}

func (*offerPlanQueryTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// TestOfferJournalPlan запускается отдельно: OFFERS_PLAN_TEST=1 go test -tags integration
// ./internal/infrastructure/postgres -run '^TestOfferJournalPlan$' -count=1 -v.
// По умолчанию 100 000 товаров; OFFERS_PLAN_TENANTS=1000 увеличивает набор до миллиона.
// Время и планы только выводятся: пороги зависят от оборудования и не годятся для CI.
func TestOfferJournalPlan(t *testing.T) {
	if os.Getenv("OFFERS_PLAN_TEST") != "1" {
		t.Skip("для нагрузочного EXPLAIN нужен OFFERS_PLAN_TEST=1")
	}

	tenants := 100
	if raw := os.Getenv("OFFERS_PLAN_TENANTS"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 999999 {
			t.Fatal("OFFERS_PLAN_TENANTS должен быть в диапазоне 1..999999")
		}
		tenants = value
	}

	pool := testPool(t)
	ctx := context.Background()
	since := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	seedOfferPlan(t, pool, tenants, since.Add(-time.Hour))

	var version, sharedBuffers, workMem string
	if err := pool.QueryRow(ctx, offerPlanEnvironment).Scan(&version, &sharedBuffers, &workMem); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s; shared_buffers=%s; work_mem=%s", version, sharedBuffers, workMem)
	t.Logf(
		"товары=%d; сигналы=%d; вердикты=%d; участники=%d",
		tenants*offerPlanProductsPerTenant,
		tenants*offerPlanProductsPerTenant,
		tenants*offerPlanProductsPerTenant/10,
		tenants,
	)

	lastTenant := fmt.Sprintf("t%06d", tenants)
	if _, err := pool.Exec(ctx, offerPlanJournalChanges, lastTenant); err != nil {
		t.Fatal(err)
	}
	trace := captureOfferJournalQuery(t, pool)
	var plan []byte
	if err := pool.QueryRow(ctx, offerPlanExplain+trace.journalSQL, trace.journalArgs...).Scan(&plan); err != nil {
		t.Fatal(err)
	}
	var result []offerPlanResult
	if err := json.Unmarshal(plan, &result); err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 || result[0].Plan.ActualRows != 3 || strings.Contains(string(plan), "catalog_products") {
		t.Fatalf("журнал не ограничился тремя ключами: %s", plan)
	}
	t.Logf("EXPLAIN (ANALYZE, BUFFERS):\n%s", plan)
	if err := pool.QueryRow(ctx, offerPlanExplain+trace.batchSQL, trace.batchArgs...).Scan(&plan); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(plan, &result); err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 || result[0].Plan.ActualRows != 3 ||
		!strings.Contains(string(plan), "catalog_products_pkey") ||
		!strings.Contains(string(plan), "catalog_tile_key") {
		t.Fatalf("плитки журнала читаются не по трём ключам: %s", plan)
	}
	t.Logf("EXPLAIN чтения трёх плиток:\n%s", plan)
}

func captureOfferJournalQuery(t *testing.T, pool *pgxpool.Pool) *offerPlanQueryTrace {
	t.Helper()

	ctx := context.Background()
	trace := &offerPlanQueryTrace{}
	config := pool.Config()
	config.ConnConfig.Tracer = trace
	tracedPool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer tracedPool.Close()

	err = postgres.NewUnitOfWork(tracedPool).Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		keys, err := tx.OfferIndexWork().Journal(ctx, "gen-1", ports.JournalMain, 100)
		if err != nil {
			return err
		}
		offers := make([]ids.OfferID, 0, len(keys))
		for _, key := range keys {
			offers = append(offers, ids.OfferID{Tenant: key.TenantID, Product: key.ProductID})
		}
		_, err = tx.Offers().Tiles(ctx, offers, nil)
		return err
	})
	if err != nil || trace.journalSQL == "" || trace.batchSQL == "" {
		t.Fatalf("не перехвачен SQL журнала или плиток: %v", err)
	}
	return trace
}

func seedOfferPlan(t *testing.T, pool *pgxpool.Pool, tenants int, at time.Time) {
	t.Helper()

	ctx := context.Background()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	// Лимит выдачи сохраняется. Запас нужен только для загрузки фикстуры и её дельт.
	if _, err := conn.Exec(ctx, offerPlanSeedTimeout); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := conn.Exec(ctx, offerPlanResetTimeout); err != nil {
			t.Error(err)
		}
	}()

	for _, seed := range []struct {
		sql  string
		args []any
	}{
		{
			sql:  offerPlanSeedTenants,
			args: []any{tenants, at},
		},
		{
			sql:  offerPlanSeedParticipants,
			args: []any{at},
		},
		{
			sql:  offerPlanSeedProducts,
			args: []any{offerPlanProductsPerTenant, at},
		},
		{
			sql:  offerPlanSeedSignals,
			args: []any{at},
		},
		{
			sql:  offerPlanSeedVerdicts,
			args: []any{at},
		},
		{
			sql: offerPlanAnalyze,
		},
	} {
		if _, err := conn.Exec(ctx, seed.sql, seed.args...); err != nil {
			t.Fatal(err)
		}
	}
}
