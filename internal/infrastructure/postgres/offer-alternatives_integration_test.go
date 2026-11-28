//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	alternativesTargetModel = `UPDATE catalog_products
        SET card = card || '{"modelKey":"target","publication":{"published":true}}'::jsonb
        WHERE length(product_id) < 7`
	alternativesOtherModels = `UPDATE catalog_products SET card = card ||
        jsonb_build_object('modelKey', tenant_id || ':' || product_id, 'publication', '{"published":true}'::jsonb)
        WHERE length(product_id) = 7`
	alternativesPlanVerdicts = offerPlanSeedVerdicts + ` AND length(product_id) = 7`
)

func TestOfferAlternativesPlanAndLimits(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	seedAlternativesPlan(t, pool)

	trace := &readPlanTrace{match: "WITH model_offers AS"}
	config := pool.Config()
	config.ConnConfig.Tracer = trace
	traced, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer traced.Close()
	repo := postgres.NewOfferAlternatives(postgres.Single(traced))
	selection, err := repo.SelectAlternatives(ctx, "target", "alt-00")
	const expectedRows = ports.MaxOffersPerAlternativeShop + (ports.MaxAlternativeShops-1)*3
	if err != nil || selection.Total != 30 || !selection.Truncated || len(selection.IDs) != expectedRows {
		t.Fatalf(
			"отбор: магазинов=%d, предложений=%d, усечение=%v, ошибка=%v",
			selection.Total,
			len(selection.IDs),
			selection.Truncated,
			err,
		)
	}
	checkAlternativeOfferLimits(t, selection)
	if trace.sql == "" {
		t.Fatal("запрос альтернатив не перехвачен")
	}
	checkMarketplaceReadPlan(t, pool, trace.sql, trace.args, []string{"catalog_products_model_key"}, expectedRows)
}

func seedAlternativesPlan(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	uow := postgres.NewUnitOfWork(pool)
	for n := 0; n <= 30; n++ {
		count := 3
		if n == 1 {
			count = 60
		}
		seedRecommendationProducts(t, uow, ids.TenantID(fmt.Sprintf("alt-%02d", n)), count)
	}
	for _, seed := range []struct {
		sql  string
		args []any
	}{
		{sql: alternativesTargetModel},
		{sql: offerPlanSeedProducts, args: []any{250, at(0)}},
		{sql: alternativesOtherModels},
		{sql: alternativesPlanVerdicts, args: []any{at(0)}},
		{sql: offerPlanAnalyze},
	} {
		if _, err := pool.Exec(context.Background(), seed.sql, seed.args...); err != nil {
			t.Fatalf("подготовка плана (%s): %v", seed.sql, err)
		}
	}
}

func checkAlternativeOfferLimits(t *testing.T, selection ports.AlternativeSelection) {
	t.Helper()
	byShop := map[ids.TenantID]int{}
	for _, id := range selection.IDs {
		byShop[id.Tenant]++
		if id.Tenant == "alt-01" && id.Product == "p51" {
			t.Fatal("выбран вариант за пределами 50 лучших")
		}
	}
	if len(byShop) != ports.MaxAlternativeShops || byShop["alt-00"] != 0 ||
		byShop["alt-01"] != ports.MaxOffersPerAlternativeShop {
		t.Fatal(byShop)
	}
}
