//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	httpkit "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	httpoperator "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/operator"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/operator"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	transport "github.com/proshop-app/proshop-marketplace/internal/interfaces/http"
)

const (
	operatorUpdatesPath = "/api/v1/operator/updates"
	addUpdateCandidate  = `WITH tenant AS (
	    INSERT INTO tenants (tenant_id, slug, status, event_at, version, updated_at)
	    VALUES ($1, $1, 'active', now(), 1, now())
	    RETURNING tenant_id
	)
	INSERT INTO participants (tenant_id, slug, name, version, created_at, updated_at, delivery_valid, card_ready)
	SELECT tenant_id, tenant_id, 'Магазин', 1, now(), now(), $2, $2 FROM tenant`
	addUpdateCase = `INSERT INTO moderation_cases
	    (id, tenant_id, product_id, revision, source, status, reasons, note, opened_at, version)
	    VALUES ($1, 't1', $2, 1, 'rule', 'open', '[]', '', now(), 1)`
	readyUpdateShop = `UPDATE participants SET delivery_valid = true, card_ready = true,
	    updated_at = clock_timestamp() WHERE tenant_id = 't2'`
	seedUpdateTenants = `INSERT INTO tenants (tenant_id, slug, status, event_at, version, updated_at)
        SELECT i::text, i::text, 'active', now(), 1, now() FROM generate_series(1, 30000) i`
	seedUpdateParticipants = `INSERT INTO participants
        (tenant_id, slug, name, version, created_at, updated_at, stage, delivery_valid, card_ready, awaiting_review)
        SELECT tenant_id, slug, 'Магазин', 1,
            updated_at - (30001 - tenant_id::int) * interval '1 second', updated_at,
            CASE WHEN tenant_id = '2' THEN 'returned' ELSE 'candidate' END,
            tenant_id::int <> 3, tenant_id::int <> 4, tenant_id::int < 100 AND tenant_id::int <> 5
        FROM tenants`
	seedUpdateModeration = `INSERT INTO moderation_cases
        (id, tenant_id, product_id, revision, source, status, reasons, note, opened_at, version)
        SELECT md5(i::text)::uuid, '1', i::text, 1, 'rule',
            CASE WHEN i < 100 THEN 'open' ELSE 'allowed' END,
            '[]', '', clock_timestamp() - (100001 - i) * interval '1 second', 1
        FROM generate_series(1, 100000) i`
	seedUpdatePurges = `INSERT INTO marketplace_tenant_deletions (tenant_id, complete, updated_at)
        SELECT 'purged-' || i, true, now() - i * interval '1 second' FROM generate_series(1, 2000) i`
	seedUpdateReturns = `INSERT INTO marketplace_returns
	    (tenant_id, id, purchase_id, snapshot, revision, deadline_at, open_dispute, dispute_changed_at)
	    SELECT 't1', md5(i::text)::uuid, $1, '{}', 1, now(), i % 10 = 0,
	        CASE WHEN i % 10 = 0 THEN now() - i * interval '1 second' END
	    FROM generate_series(1, 10000) i`
)

type countingOperatorUpdates struct {
	ports.OperatorUpdatesReader
	calls int
}

func (r *countingOperatorUpdates) ReadOperatorUpdates(ctx context.Context) (ports.OperatorUpdates, error) {
	r.calls++
	return r.OperatorUpdatesReader.ReadOperatorUpdates(ctx)
}

func TestOperatorUpdatesRoute(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	now := fake.NewClock(at(0))
	reader := &countingOperatorUpdates{OperatorUpdatesReader: postgres.NewOperatorUpdates(core.Single(pool))}
	handler := operatorUpdatesHandler(reader, now)
	for _, token := range []string{"", "wrong"} {
		for _, path := range []string{operatorUpdatesPath, operatorUpdatesPath + "/arrivals"} {
			response := getOperatorUpdates(handler, path, token)
			if response.Code != http.StatusUnauthorized || reader.calls != 0 {
				t.Fatal(response.Code, response.Body.String(), reader.calls)
			}
		}
	}

	if err := postgres.MigrateDownTo(ctx, pool, 90); err != nil {
		t.Fatal(err)
	}
	execUpdateSQL(t, pool, addUpdateCandidate, "t1", true)
	execUpdateSQL(t, pool, addUpdateCase, "00000000-0000-0000-0000-000000000001", "p1")
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	initial := readUpdateSnapshot(t, handler)
	if initial.Participants.Version <= 0 || initial.Moderation.Version <= 0 ||
		initial.Participants.Waiting != 1 || initial.Moderation.Waiting != 1 {
		t.Fatalf("начальный снимок: %+v", initial)
	}

	execUpdateSQL(t, pool, addUpdateCandidate, "t2", false)
	execUpdateSQL(t, pool, readyUpdateShop)
	decideUpdateCase(t, pool)
	execUpdateSQL(t, pool, addUpdateCase, "00000000-0000-0000-0000-000000000002", "p2")
	now.Advance(4999 * time.Millisecond)
	if cached := readUpdateSnapshot(t, handler); cached != initial || reader.calls != 1 {
		t.Fatal(cached, initial, reader.calls)
	}
	now.Advance(time.Millisecond)

	current := readUpdateSnapshot(t, handler)
	if current.Participants.Version <= initial.Participants.Version || current.Participants.Waiting != 2 ||
		current.Moderation.Version <= initial.Moderation.Version || current.Moderation.Waiting != 1 ||
		current.ObservedAt <= initial.ObservedAt || reader.calls != 2 {
		t.Fatal(current, initial, reader.calls)
	}

	assertOperatorArrivals(t, handler, "participants", initial.ObservedAt, current.ObservedAt, 1)
	assertOperatorArrivals(t, handler, "moderation", initial.ObservedAt, current.ObservedAt, 1)
	assertOperatorArrivals(t, handler, "moderation", 1, initial.ObservedAt, 1)
	badPath := operatorUpdatesPath + "/arrivals?section=returnDisputes&after=1&through=2"
	bad := getOperatorUpdates(handler, badPath, "operator-token")
	if bad.Code != http.StatusBadRequest {
		t.Fatal(bad.Code, bad.Body.String())
	}
}

func TestOperatorUpdatesQueryPlan(t *testing.T) {
	pool := testPool(t)
	execUpdateSQL(t, pool, seedUpdateTenants)
	execUpdateSQL(t, pool, seedUpdateParticipants)
	execUpdateSQL(t, pool, seedUpdateModeration)
	execUpdateSQL(t, pool, seedUpdatePurges)
	purchase := seedCheckoutList(t, postgres.NewUnitOfWork(pool))[3].ID()
	execUpdateSQL(t, pool, seedUpdateReturns, purchase)
	for _, table := range []string{
		"participants",
		"moderation_cases",
		"marketplace_tenant_deletions",
		"marketplace_returns",
	} {
		execUpdateSQL(t, pool, "VACUUM (ANALYZE) "+table)
	}
	plan := readUpdatePlan(t, pool, postgres.ExplainOperatorUpdates)
	for _, want := range []string{
		"Index Only Scan using participants_queue",
		"Index Only Scan Backward using participants_updated_idx",
		"Index Only Scan Backward using moderation_cases_updated_idx",
		"Index Only Scan Backward using marketplace_tenant_deletions_updated_idx",
		"Index Only Scan Backward using marketplace_returns_dispute_changed_idx",
		"rows=95 loops=1",
		"rows=99 loops=1",
	} {
		if !strings.Contains(plan, want) {
			t.Errorf("в плане нет %q", want)
		}
	}
	if !strings.Contains(plan, "Index Only Scan using moderation_case_open_id") &&
		!strings.Contains(plan, "Index Only Scan using moderation_case_tenant_open") &&
		!strings.Contains(plan, "Index Only Scan using moderation_case_source_open_id") {
		t.Error("ожидалось чтение частичного индекса открытых дел")
	}
	if strings.Contains(plan, "Seq Scan") {
		t.Fatal("план читает таблицу целиком")
	}
	for _, line := range strings.Split(plan, "\n") {
		if strings.Contains(line, "Index Only Scan Backward") && !strings.Contains(line, "rows=1 loops=1") {
			t.Errorf("чтение максимума должно вернуть одну строку: %s", line)
		}
	}
	through := time.Now()
	after := through.Add(-30 * time.Second)
	for _, item := range []struct {
		query string
		index string
	}{
		{query: postgres.ExplainParticipantArrivals, index: "participants_created_idx"},
		{query: postgres.ExplainModerationArrivals, index: "moderation_cases_opened_idx"},
	} {
		plan := readUpdatePlan(t, pool, item.query, after, through)
		if !strings.Contains(plan, "Index Only Scan using "+item.index) || !strings.Contains(plan, "Index Cond:") {
			t.Errorf("ожидалось диапазонное чтение через %s", item.index)
		}
	}
}

func decideUpdateCase(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	uow := postgres.NewUnitOfWork(pool)
	err := uow.Do(context.Background(), func(ctx context.Context, tx ports.Tx) error {
		repo := tx.ModerationCases()
		item, err := repo.Open(ctx, "t1", "p1")
		if err != nil {
			return err
		}
		if _, err := item.Decide(1, 1, moderation.Allow, "Проверено", at(1)); err != nil {
			return err
		}
		return repo.Save(ctx, item)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func operatorUpdatesHandler(reader ports.OperatorUpdatesReader, now ports.Clock) http.Handler {
	return transport.NewHandler(transport.Deps{
		Budget: httpkit.Budget{
			RequestTimeout:         time.Minute,
			ReferenceImportTimeout: time.Minute,
		},
		Operator: httpoperator.Dependencies{
			Token:   "operator-token",
			Updates: operator.NewUpdates(reader, now),
		},
		Registerer: prometheus.NewRegistry(),
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
}

func getOperatorUpdates(handler http.Handler, path, token string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, path, nil)
	request.Header.Set("X-Marketplace-Money-Unit", "RUB")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func readUpdateSnapshot(t *testing.T, handler http.Handler) ports.OperatorUpdates {
	t.Helper()
	var result ports.OperatorUpdates
	readUpdateResponse(t, handler, operatorUpdatesPath, &result)
	return result
}

func assertOperatorArrivals(t *testing.T, handler http.Handler, section string, after, through, want int64) {
	t.Helper()
	path := fmt.Sprintf("%s/arrivals?section=%s&after=%d&through=%d", operatorUpdatesPath, section, after, through)
	var result struct {
		Added int64 `json:"added"`
	}
	readUpdateResponse(t, handler, path, &result)
	if result.Added != want {
		t.Fatalf("%s: поступило %d, ожидалось %d", section, result.Added, want)
	}
}

func readUpdateResponse(t *testing.T, handler http.Handler, path string, dst any) {
	t.Helper()
	response := getOperatorUpdates(handler, path, "operator-token")
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(response.Code, response.Body.String(), response.Header())
	}
	if err := json.Unmarshal(response.Body.Bytes(), dst); err != nil {
		t.Fatal(response.Body.String(), err)
	}
}

func readUpdatePlan(t *testing.T, pool *pgxpool.Pool, statement string, args ...any) string {
	t.Helper()
	rows, err := pool.Query(context.Background(), statement, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var lines []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	plan := strings.Join(lines, "\n")
	t.Logf("План PostgreSQL:\n%s", plan)
	return plan
}

func execUpdateSQL(t *testing.T, pool *pgxpool.Pool, statement string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), statement, args...); err != nil {
		t.Fatal(err)
	}
}
