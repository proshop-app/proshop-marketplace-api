//go:build integration

package postgres_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const manyItemShops = `INSERT INTO tenants (tenant_id,slug,status,event_at,version,updated_at)
    SELECT 'seller-'||n,'seller-'||n,'active',$1,1,$1 FROM generate_series(1,1001) n`
const manyItemParticipants = `INSERT INTO participants
    (tenant_id,slug,name,stage,enabled,version,created_at,updated_at,delivery_valid,delivery_settings)
    SELECT tenant_id,slug,slug,'connected',true,1,$1,$1,true,'{"regions":["RU-MOW"],"carriers":["cdek","yandex"]}'
    FROM tenants WHERE tenant_id LIKE 'seller-%'`
const allowManyItems = `INSERT INTO moderation_verdicts
    (tenant_id,product_id,revision,rules_revision,taxonomy_version,status,reasons,decided_by,version,updated_at)
    SELECT tenant_id,'p1',1,1,1,'allowed','[]','rule',1,$1 FROM tenants WHERE tenant_id LIKE 'seller-%'`

func TestCatalogItemSingleDocumentForThousandShops(t *testing.T) {
	f := newItemTestFixture(t)
	ctx := context.Background()
	testItemExec(t, f.pool, manyItemShops, at(0))
	testItemExec(t, f.pool, manyItemParticipants, at(0))
	events := make([]appcatalog.ProductEvent, 1001)
	for i := range events {
		events[i] = itemTestEvent(ids.TenantID("seller-"+strconv.Itoa(i+1)), "p1", "Acme", "L1212", 0, 1)
	}
	for i := 0; i < 1000; i += 100 {
		if err := f.projector.ApplyProducts(ctx, events[i:i+100]); err != nil {
			t.Fatal(err)
		}
	}
	testItemExec(t, f.pool, allowManyItems, at(1))
	store := postgres.NewItemProjection(core.Single(f.pool), itemTestImageOrigin)
	docs, err := store.PendingItems(ctx, 200)
	if err != nil || len(docs) != 1 || docs[0].Item.SellersCount != 1000 {
		t.Fatalf("состав до добавления: %d, %v", len(docs), err)
	}
	if err := store.ConfirmItems(ctx, docs); err != nil {
		t.Fatal(err)
	}
	before := f.link(t, "seller-1", "p1")
	f.apply(t, events[1000])
	docs, err = store.PendingItems(ctx, 200)
	if err != nil || len(docs) != 1 || docs[0].Item.SellersCount != 1001 || len(docs[0].TenantIDs) != 1001 {
		t.Fatalf("состав после добавления: %d, %v", len(docs), err)
	}
	if after := f.link(t, "seller-1", "p1"); after != before {
		t.Fatal("изменена карточка первого продавца")
	}
}

func TestCatalogItemAssignmentBatchBudget(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	config := pool.Config()
	trace := new(revalidationSQLTrace)
	config.ConnConfig.Tracer = trace
	measured, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer measured.Close()
	projector := seedProjectionIntake(ctx, t, postgres.NewUnitOfWork(measured), pool, 0)
	for _, size := range []int{1, 50} {
		events := make([]appcatalog.ProductEvent, size)
		for i := range events {
			events[i] = intakeScaleEvent(i, 1, strconv.Itoa(size)+"-")
		}
		trace.reset()
		if err := projector.ApplyProducts(ctx, events); err != nil {
			t.Fatal(err)
		}
		queries := trace.snapshot()
		n := 0
		for _, sql := range queries {
			if strings.Contains(sql, "jsonb_to_recordset") && strings.Contains(sql, "catalog_items") {
				n++
			}
		}
		if n != 2 {
			t.Fatalf("%d товаров, %d запросов привязки", size, n)
		}
		t.Logf("%d товаров: %d SQL, из них %d на привязку", size, len(queries), n)
	}
}
