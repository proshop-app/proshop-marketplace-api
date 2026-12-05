//go:build integration

package postgres_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/random"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

type candidateRaceResult struct {
	ids []appreference.CandidateResult
	err error
}

func TestBrandCandidateIntakeBatchStatementCount(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	seedUOW := postgres.NewUnitOfWork(pool)
	seedTenant(t, seedUOW, "shop-a", "shop-a", participant.TenantActive)
	seedTenant(t, seedUOW, "shop-b", "shop-b", participant.TenantActive)
	counter := &statementCounter{}
	uow := checkoutListUnitOfWork(t, pool, counter)
	intake := realCandidateIntake(uow)
	first := make([]appreference.CandidateRequest, 200)
	second := make([]appreference.CandidateRequest, 200)
	for i := range first {
		name := fmt.Sprintf("Тестовый бренд %d", i)
		first[i] = pgCandidateRequest("shop-a", name)
		second[i] = pgCandidateRequest("shop-b", name)
	}
	newRows := checkIntakeQueries(t, intake, counter, "shop-a", first, 11)
	replay := checkIntakeQueries(t, intake, counter, "shop-a", first, 5)
	existing := checkIntakeQueries(t, intake, counter, "shop-b", second, 7)
	if !slices.Equal(newRows, replay) {
		t.Fatal("повтор пачки изменил квитанции")
	}
	for i, row := range newRows {
		if _, err := ids.ParseUUID(string(row.CandidateID)); err != nil || existing[i].CandidateID != row.CandidateID {
			t.Fatalf("некорректный ID или дубль в записи %d: %+v %+v", i, row, existing[i])
		}
	}
	var entries, receipts, tasks int
	err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM reference.entries WHERE source='shop_import'),
		(SELECT count(*) FROM reference.candidate_receipts),
		(SELECT count(*) FROM outbox WHERE kind='reference.changed')`).
		Scan(&entries, &receipts, &tasks)
	if err != nil || entries != 200 || receipts != 400 || tasks != 1 {
		t.Fatalf("записи %d, квитанции %d, задачи %d: %v", entries, receipts, tasks, err)
	}
}

func TestBrandCandidateIntakeConcurrentReplicas(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool := testPool(t)
	setup := postgres.NewUnitOfWork(pool)
	tenants := []ids.TenantID{"shop-a", "shop-b", "shop-c"}
	for _, tenant := range tenants {
		seedTenant(t, setup, tenant, string(tenant), participant.TenantActive)
	}
	start := make(chan struct{})
	results := make(chan candidateRaceResult, len(tenants))
	for _, tenant := range tenants {
		replica := realCandidateIntake(checkoutListUnitOfWork(t, pool, nil))
		safego.Go("brand-candidate-race", func() {
			<-start
			items := []appreference.CandidateRequest{pgCandidateRequest(tenant, "Ёлка")}
			got, err := replica.SubmitBrands(ctx, tenant, items)
			results <- candidateRaceResult{ids: got, err: err}
		})
	}
	close(start)
	winner := ids.UUID("")
	for range tenants {
		select {
		case result := <-results:
			if result.err != nil || len(result.ids) != 1 {
				t.Fatal(result)
			}
			id := result.ids[0].CandidateID
			if winner != "" && id != winner {
				t.Fatalf("параллельные заявки дали %s и %s", winner, id)
			}
			winner = id
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	var entries, receipts int
	err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM reference.entries WHERE source='shop_import'),
		(SELECT count(*) FROM reference.candidate_receipts)`).Scan(&entries, &receipts)
	if err != nil || entries != 1 || receipts != len(tenants) {
		t.Fatalf("записи %d, квитанции %d: %v", entries, receipts, err)
	}
}

func checkIntakeQueries(
	t *testing.T,
	intake *appreference.CandidateIntake,
	counter *statementCounter,
	tenant ids.TenantID,
	items []appreference.CandidateRequest,
	expected int64,
) []appreference.CandidateResult {
	t.Helper()
	counter.statements.Store(0)
	got, err := intake.SubmitBrands(context.Background(), tenant, items)
	queries := counter.statements.Load()
	t.Logf("%s: %d заявок, %d SQL с BEGIN/COMMIT", tenant, len(items), queries)
	if err != nil || queries != expected || len(got) != len(items) {
		t.Fatalf("SQL %d из %d, квитанции %d из %d: %v", queries, expected, len(got), len(items), err)
	}
	return got
}

func pgCandidateRequest(tenant ids.TenantID, name string) appreference.CandidateRequest {
	key := reference.Key(name)
	sum := sha256.Sum256([]byte(fmt.Sprintf(`[%q,%q]`, tenant, key)))
	return appreference.CandidateRequest{Key: key, Name: name, RequestID: fmt.Sprintf("%x", sum)}
}

func realCandidateIntake(uow *postgres.UnitOfWork) *appreference.CandidateIntake {
	clock := fake.NewClock(at(0))
	service := appreference.NewService(uow, clock, random.IDs{}, nil, appreference.Config{})
	return appreference.NewCandidateIntake(service, fake.NewLimiter())
}
