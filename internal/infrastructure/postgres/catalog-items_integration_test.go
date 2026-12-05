//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

const itemTestImageOrigin = "https://bucket.example"

const seedItemRegistry = `INSERT INTO tenants (tenant_id,slug,status,event_at,version,updated_at)
	SELECT n,n,'active',$1,1,$1 FROM unnest(ARRAY['shop-a','shop-b','shop-c']) n`

const seedItemParticipants = `INSERT INTO participants (tenant_id,slug,name,stage,enabled,version,created_at,updated_at)
	SELECT tenant_id,slug,slug,'connected',true,1,$1,$1 FROM tenants`

const seedItemDelivery = `UPDATE participants SET delivery_valid=true,
	delivery_settings='{"regions":["RU-MOW"],"carriers":["cdek","yandex"]}'::jsonb
	WHERE tenant_id IN ('shop-a','shop-b','shop-c')`

const seedItemVerdict = `INSERT INTO moderation_verdicts (
	tenant_id,product_id,revision,rules_revision,taxonomy_version,status,reasons,decided_by,version,updated_at
) VALUES ($1,$2,1,1,1,'allowed','[]','rule',1,$3)`

const readTestItemLink = `SELECT COALESCE(item_id,0),COALESCE(item_link_source,''),version
	FROM catalog_products WHERE (tenant_id,product_id)=($1,$2)`

type itemTestFixture struct {
	pool      *pgxpool.Pool
	uow       *postgres.UnitOfWork
	projector *appcatalog.Projector
}

type itemTestLink struct {
	item, version int64
	source        string
}

func TestCatalogItemAssignmentRace(t *testing.T) {
	f := newItemTestFixture(t)
	ctx := context.Background()
	start := make(chan struct{})
	out := make(chan error, 2)
	for _, tenant := range []ids.TenantID{"shop-a", "shop-b"} {
		event := itemTestEvent(
			tenant,
			"p1",
			"Acme",
			map[ids.TenantID]string{
				"shop-a": "L.12.12",
				"shop-b": "L1212",
			}[tenant],
			0,
			1,
		)
		safego.Run(
			"assign-item-test",
			func() error {
				<-start
				return f.projector.ApplyProduct(ctx, event)
			},
			func(err error) { out <- err },
		)
	}
	close(start)
	for range 2 {
		if err := <-out; err != nil {
			t.Fatal(err)
		}
	}
	a := f.link(t, "shop-a", "p1")
	b := f.link(t, "shop-b", "p1")
	if a.item == 0 || a.item != b.item || a.source == b.source ||
		a.source != catalog.ItemCreated && b.source != catalog.ItemCreated {
		t.Fatal(a, b)
	}
}

func newItemTestFixture(t *testing.T) itemTestFixture {
	t.Helper()
	pool := testPool(t)
	testItemExec(t, pool, seedItemRegistry, at(0))
	testItemExec(t, pool, seedItemParticipants, at(0))
	testItemExec(t, pool, seedItemDelivery)
	uow := postgres.NewUnitOfWork(pool)
	f := itemTestFixture{
		pool:      pool,
		uow:       uow,
		projector: appcatalog.NewProjector(uow, fake.NewClock(at(0)), nil, itemTestImageOrigin),
	}
	f.tx(t, func(ctx context.Context, tx ports.Tx) error {
		return tx.Taxonomy().Save(ctx, itemTestTaxonomy(), 0)
	})
	return f
}

func itemTestTaxonomy() taxonomy.Definition {
	return taxonomy.Definition{
		Version: 1,
		Attributes: []taxonomy.Attribute{
			{Code: "brand", Name: "Бренд", Type: "string", Dictionary: "brand"},
			{Code: "model", Name: "Модель", Type: "string"},
			{Code: "gtin", Name: "Штрихкод", Type: "string", Format: "gtin"},
		},
		Categories: []taxonomy.Category{{ID: "drill", Name: "Дрели", Slug: "drill", Schema: "drill"}},
		Schemas: map[string]taxonomy.Schema{
			"drill": {
				Attributes: []string{"brand", "model", "gtin"},
				Optional:   []string{"brand", "model", "gtin"},
			},
		},
	}
}

func itemTestEvent(
	tenant ids.TenantID, product ids.ProductID, brand, model string, selected taxonomy.ItemSelection, revision int64,
) appcatalog.ProductEvent {
	return appcatalog.ProductEvent{Snapshot: catalog.Snapshot{
		TenantID:  tenant,
		ProductID: product,
		Revision:  revision,
		HasPrice:  true,
		Price:     money.FromKopecks(10000),
		BasePrice: money.FromKopecks(10000),
		At:        at(int(revision)),
		Card: catalog.Card{
			Name:    "Дрель " + model,
			Visible: true,
			Marketplace: &taxonomy.Card{
				CategoryID: "drill",
				Published:  true,
				ItemID:     selected,
				Attributes: map[string]json.RawMessage{
					"brand": json.RawMessage(strconv.Quote(brand)),
					"model": json.RawMessage(strconv.Quote(model)),
				},
			},
		},
	}}
}

func (f itemTestFixture) apply(t *testing.T, event appcatalog.ProductEvent) {
	t.Helper()
	if err := f.projector.ApplyProduct(context.Background(), event); err != nil {
		t.Fatal(err)
	}
}

func (f itemTestFixture) tx(t *testing.T, work func(context.Context, ports.Tx) error) {
	t.Helper()
	if err := f.uow.Do(context.Background(), work); err != nil {
		t.Fatal(err)
	}
}

func (f itemTestFixture) link(t *testing.T, tenant ids.TenantID, product ids.ProductID) itemTestLink {
	t.Helper()
	var link itemTestLink
	err := f.pool.QueryRow(context.Background(), readTestItemLink, tenant, product).Scan(
		&link.item,
		&link.source,
		&link.version,
	)
	if err != nil {
		t.Fatal(err)
	}
	return link
}

func testItemExec(t *testing.T, pool *pgxpool.Pool, query string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func TestCatalogItemOperatorsAndMembership(t *testing.T) {
	f := newItemTestFixture(t)
	ctx := context.Background()
	f.apply(t, itemTestEvent("shop-a", "p1", "Acme", "L.12.12", 0, 1))
	first := f.link(t, "shop-a", "p1")
	selected := taxonomy.ItemSelection(first.item)
	f.apply(t, itemTestEvent("shop-b", "p2", "Acme", "L1212", selected, 1))
	f.apply(t, itemTestEvent("shop-c", "p3", "Other", "L1212", selected, 1))
	other := f.link(t, "shop-c", "p3")
	if f.link(t, "shop-b", "p2").item != first.item || other.item == 0 || other.item == first.item {
		t.Fatal(first, other)
	}
	for _, key := range []ids.OfferID{{Tenant: "shop-a", Product: "p1"}, {Tenant: "shop-b", Product: "p2"}} {
		testItemExec(t, f.pool, seedItemVerdict, key.Tenant, key.Product, at(1))
	}
	r := postgres.NewOperatorItems(postgres.Single(f.pool))
	operator := catalogitem.NewOperator(r, r, slog.Default())
	from, err := operator.Item(ctx, other.item)
	if err != nil {
		t.Fatal(err)
	}
	target, err := operator.Item(ctx, first.item)
	if err != nil || target.Sellers != 2 {
		t.Fatal(target, err)
	}
	conflicts, err := operator.Conflicts(ctx, catalogitem.Page{State: "open", Limit: 10})
	if err != nil || len(conflicts) != 1 || conflicts[0].Reason != "identity_mismatch" {
		t.Fatal(conflicts, err)
	}
	if _, err := operator.Resolve(ctx, conflicts[0].ID, conflicts[0].Version, nil, "operator"); err != nil {
		t.Fatal(err)
	}
	if _, err := operator.Merge(ctx, from.ID, from.Version, target.ID, target.Version, "operator"); err != nil {
		t.Fatal(err)
	}
	if moved, err := operator.MoveOffers(ctx); err != nil || moved != 1 {
		t.Fatal(moved, err)
	}
	if moved := f.link(t, "shop-c", "p3"); moved.item != first.item {
		t.Fatal(moved)
	}
	link := f.link(t, "shop-b", "p2")
	offerID := ids.OfferID{Tenant: "shop-b", Product: "p2"}
	if err := operator.Detach(ctx, link.item, offerID, link.version, "operator"); err != nil {
		t.Fatal(err)
	}
	f.apply(t, itemTestEvent("shop-b", "p2", "Acme", "L1212", 0, 2))
	if l := f.link(t, "shop-b", "p2"); l.item != 0 {
		t.Fatal(l)
	}
}

func TestCatalogItemWeakModelAndExplicitNull(t *testing.T) {
	f := newItemTestFixture(t)
	f.apply(t, itemTestEvent("shop-a", "p1", "Acme", "Classic", 0, 1))
	f.apply(t, itemTestEvent("shop-b", "p2", "Acme", "Classic", 0, 1))
	if f.link(t, "shop-a", "p1").item == f.link(t, "shop-b", "p2").item {
		t.Fatal("обозначение без цифры связало товары")
	}
	f.apply(t, itemTestEvent("shop-a", "p1", "Acme", "K-1", 0, 2))
	f.apply(t, itemTestEvent("shop-b", "p2", "Acme", "K-1", taxonomy.SeparateItem, 2))
	link := f.link(t, "shop-b", "p2")
	if link.item == f.link(t, "shop-a", "p1").item {
		t.Fatal("явный null привязан к существующей записи")
	}
	f.apply(t, itemTestEvent("shop-b", "p2", "Acme", "K-1", taxonomy.SeparateItem, 3))
	if next := f.link(t, "shop-b", "p2"); next.item != link.item {
		t.Fatal("повторное создание при неизменном выборе")
	}
}

func TestCatalogItemBackfillResumesOnUnassignedRows(t *testing.T) {
	f := newItemTestFixture(t)
	ctx := context.Background()
	f.apply(t, itemTestEvent("shop-a", "p1", "Acme", "L.12.12", 0, 1))
	f.apply(t, itemTestEvent("shop-b", "p1", "Acme", "L1212", 0, 1))
	before := f.link(t, "shop-a", "p1")
	// Две строки старой проекции до назначения номера. Первая пачка полностью зафиксирована.
	testItemExec(t, f.pool, `UPDATE catalog_products SET item_id=NULL,item_link_source=NULL`)
	n, err := appcatalog.BackfillItems(ctx, f.uow, 1, "https://bucket.example")
	if err != nil || n != 2 {
		t.Fatal(n, err)
	}
	a, b := f.link(t, "shop-a", "p1"), f.link(t, "shop-b", "p1")
	if a.item != before.item || a.item != b.item || a.version <= before.version {
		t.Fatal(before, a, b)
	}
	n, err = appcatalog.BackfillItems(ctx, f.uow, 1, "https://bucket.example")
	if err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestCatalogItemOperatorPages(t *testing.T) {
	f := newItemTestFixture(t)
	ctx := context.Background()
	event := itemTestEvent("shop-a", "p1", "Acme", "L1212", 0, 1)
	event.Snapshot.Card.Name = "Дрель   ACME"
	f.apply(t, event)
	number := f.link(t, "shop-a", "p1").item
	reader := postgres.NewOperatorItems(postgres.Single(f.pool))
	page := catalogitem.Page{State: "active", NamePrefix: "дрель ac", Limit: 10}
	items, err := reader.Items(ctx, page)
	if err != nil || len(items) != 1 || items[0].ID != number {
		t.Fatal(items, err)
	}
	rows, err := reader.Offers(ctx, number, page)
	if err != nil || len(rows) != 1 || rows[0].Key.Product != "p1" {
		t.Fatal(rows, err)
	}
	page.AfterOffer = rows[0].Key
	rows, err = reader.Offers(ctx, number, page)
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	if _, err := reader.Offers(ctx, number+1, page); !errors.Is(err, catalog.ErrItemMissing) {
		t.Fatal(err)
	}
}
