//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	app "github.com/proshop-app/proshop-marketplace/internal/application/participant"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func TestRankingPublicationAndStockSalesUseOneTileWrite(t *testing.T) {
	pool := testPool(t)
	uow := postgres.NewUnitOfWork(pool)
	seedReadParticipant(t, uow, "shop", true)

	saveRankingProduct(t, uow, "shop", "p1", 1, 2, false)
	saveRankingProduct(t, uow, "shop", "p2", 1, 4, false)

	clock := fake.NewClock(at(5))
	index := fake.NewIndex()
	indexer := appcatalog.NewIndexer(fake.EmptyItemCatalog{}, uow, index, clock, 200, nil, nil, time.Minute)
	indexNow := func() ports.OfferDocument {
		t.Helper()
		job := ports.SyncOfferTask("shop", "p1", clock.Now())
		task := ports.Task{Kind: job.Kind, TenantID: job.TenantID, Payload: job.Payload}
		return singleRankingTile(t, indexer, index, task)
	}
	if hidden := indexNow(); hidden.Visible || !hidden.FirstPublishedAt.IsZero() {
		t.Fatalf("у скрытой плитки появилась дата: %+v", hidden)
	}

	saveRankingProduct(t, uow, "shop", "p1", 2, 2, true)
	first := indexNow()
	if !first.Visible || first.FirstPublishedAt.IsZero() || first.SalesCount != 6 {
		t.Fatalf("первая публикация и продажи двух SKU: %+v", first)
	}

	projector := appcatalog.NewProjector(uow, clock, nil, "https://bucket.example")
	queue := postgres.NewTaskQueue(core.Single(pool))
	for _, step := range []struct {
		revision int64
		sales    int64
	}{
		{1, 2},
		{2, 3},
		{3, 2},
	} {
		event := appcatalog.StockEvent{
			TenantID:  "shop",
			ProductID: "p1",
			Stock: catalog.StockSignal{
				At:         at(6),
				Available:  1,
				Revision:   step.revision,
				SalesCount: &step.sales,
			},
		}
		doc := applySaleAndIndexOnce(t, queue, projector, indexer, index, clock, event)
		if doc.SalesCount != step.sales+4 || !doc.FirstPublishedAt.Equal(first.FirstPublishedAt) {
			t.Fatalf("оплата/возврат на ревизии %d: %+v", step.revision, doc)
		}
	}

	saveRankingProduct(t, uow, "shop", "p1", 3, 2, false)
	if hidden := indexNow(); hidden.Visible {
		t.Fatal("плитка осталась видимой")
	}
	saveRankingProduct(t, uow, "shop", "p1", 4, 2, true)
	if republished := indexNow(); !republished.Visible || !republished.FirstPublishedAt.Equal(first.FirstPublishedAt) {
		t.Fatalf("повторная публикация сменила дату: %+v", republished)
	}
}

func applySaleAndIndexOnce(
	t *testing.T,
	queue *postgres.TaskQueue,
	projector *appcatalog.Projector,
	indexer *appcatalog.Indexer,
	index *fake.Index,
	clock ports.Clock,
	event appcatalog.StockEvent,
) ports.OfferDocument {
	t.Helper()
	ctx := context.Background()
	claim := ports.ClaimRequest{
		Kinds:      []string{ports.TaskSyncOffer},
		Now:        clock.Now(),
		LeaseUntil: clock.Now().Add(time.Minute),
		Limit:      10,
		PerTenant:  10,
	}
	if err := projector.ApplyStock(ctx, event); err != nil {
		t.Fatal(err)
	}
	result, err := queue.Claim(ctx, claim)
	if err != nil || len(result.Tasks) != 1 {
		t.Fatalf("на складскую ревизию требуется одна задача: %+v, %v", result, err)
	}
	task := result.Tasks[0]
	doc := singleRankingTile(t, indexer, index, task)
	if err := queue.Complete(ctx, task.ID, task.Attempts, clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := projector.ApplyStock(ctx, event); err != nil {
		t.Fatal(err)
	}
	result, err = queue.Claim(ctx, claim)
	if err != nil || len(result.Tasks) != 0 {
		t.Fatalf("повтор поставил задачи: %+v, %v", result, err)
	}
	return doc
}

func singleRankingTile(
	t *testing.T, indexer *appcatalog.Indexer, index *fake.Index, task ports.Task,
) ports.OfferDocument {
	t.Helper()
	before := len(index.PutBatches)
	failures := indexer.HandleOfferBatch(context.Background(), []ports.Task{task})
	if len(failures) != 1 || failures[0] != nil {
		t.Fatal(failures)
	}
	if len(index.PutBatches) != before+1 {
		t.Fatalf("задача должна записать одну пачку: %+v", index.PutBatches[before:])
	}
	batch := index.PutBatches[before]
	if len(batch) != 2 || batch[0].Tile == nil || !batch[1].AddressOnly || batch[1].ProductID != "p1" {
		t.Fatalf("в пачке ожидались плитка и адрес изменившегося SKU: %+v", batch)
	}
	return batch[0]
}

func TestTopShopsUseStoreSalesDeltaAndOfferCount(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	uow := postgres.NewUnitOfWork(pool)
	service := app.NewService(uow, fake.NewClock(at(5)), &fake.IDs{})
	for _, tenant := range []ids.TenantID{"a", "b", "c", "d"} {
		seedReadParticipant(t, uow, tenant, true)
	}
	const setNames = `UPDATE participants SET name = CASE tenant_id WHEN 'b' THEN 'Ясень' ELSE 'Берёза' END
 WHERE tenant_id IN ('b', 'd')`
	if _, err := pool.Exec(ctx, setNames); err != nil {
		t.Fatal(err)
	}
	saveRankingProduct(t, uow, "a", "p1", 1, 3, true)
	saveRankingProduct(t, uow, "a", "p2", 1, 0, true)
	saveRankingProduct(t, uow, "b", "p1", 1, 3, true)
	saveRankingProduct(t, uow, "c", "p1", 1, 2, true)
	saveRankingProduct(t, uow, "c", "p2", 1, 2, true)
	saveRankingProduct(t, uow, "d", "p1", 1, 3, true)
	for _, tenant := range []ids.TenantID{"a", "b", "c", "d"} {
		refreshRankingShop(t, service, tenant)
	}
	assertRankingShops(t, service, []ids.TenantID{"c", "a", "d", "b"})
	saveRankingProduct(t, uow, "c", "p1", 2, 1, true)
	refreshRankingShop(t, service, "c")
	assertRankingShops(t, service, []ids.TenantID{"a", "c", "d", "b"})
	if page, err := service.Shops(ctx, "", 1, 4); err != nil || page.Total != 4 || len(page.Items) != 0 {
		t.Fatalf("пустая страница должна сохранить total: %+v, %v", page, err)
	}
}

func refreshRankingShop(t *testing.T, service *app.Service, tenant ids.TenantID) {
	t.Helper()
	task := ports.Task{Kind: ports.TaskStoreCard, TenantID: tenant}
	if err := service.RefreshStoreCard(context.Background(), task); err != nil {
		t.Fatal(err)
	}
}

func assertRankingShops(t *testing.T, service *app.Service, want []ids.TenantID) {
	t.Helper()
	page, err := service.Shops(context.Background(), "", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []ids.TenantID
	for _, shop := range page.Items {
		got = append(got, shop.TenantID)
	}
	if page.Total != len(want) || !slices.Equal(got, want) {
		t.Fatalf("порядок магазинов %v, ожидался %v, всего %d", got, want, page.Total)
	}
}

func saveRankingProduct(
	t *testing.T, uow ports.UnitOfWork, tenant ids.TenantID, id ids.ProductID, revision, sales int64, visible bool,
) {
	t.Helper()
	err := uow.Do(context.Background(), func(ctx context.Context, tx ports.Tx) error {
		snap := snapshot(tenant, id, revision, int(revision))
		snap.Card.TileKey = "tile"
		snap.Card.Publication.Published = true
		snap.Card.Visible = visible
		snap.SalesCount = sales
		var product *catalog.Product
		var err error
		if revision == 1 {
			product, err = catalog.NewProduct(snap, snap.At)
		} else {
			product, err = tx.Products().Get(ctx, tenant, id)
			if err == nil {
				_, err = product.Apply(snap, snap.At)
			}
		}
		if err != nil {
			return fmt.Errorf("товар %s/%s: %w", tenant, id, err)
		}
		if err := tx.Products().Save(ctx, product); err != nil || revision != 1 {
			return err
		}
		verdict := moderation.NewVerdict(tenant, id)
		verdict.Evaluate(revision, 0, moderation.Rules{}, moderation.Input{}, snap.At)
		return tx.ModerationVerdicts().Save(ctx, verdict)
	})
	if err != nil {
		t.Fatal(err)
	}
}
