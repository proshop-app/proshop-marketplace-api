package catalog_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/offerview"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

var w3IndexingDelivery = participant.DeliverySettings{Regions: []string{"RU-MOW"}, Carriers: []string{"cdek", "yandex"}}

type unavailableBrandResolver struct {
	started chan struct{}
}

func (r *unavailableBrandResolver) ResolveDictionary(ctx context.Context, _, _ string) (string, bool, error) {
	close(r.started)
	<-ctx.Done()

	return "", false, ctx.Err()
}

func (r *unavailableBrandResolver) ResolveDictionaryBatch(
	ctx context.Context, dictionary string, texts []string,
) (map[string]string, error) {
	_, _, err := r.ResolveDictionary(ctx, dictionary, texts[0])
	return nil, err
}

func indexer(store *fake.Store, index *fake.Index, clock *fake.Clock) *appcatalog.Indexer {
	return appcatalog.NewIndexer(
		fake.EmptyItemCatalog{},
		store,
		index,
		clock,
		2,
		&fake.IndexRebuildLock{},
		nil,
		30*time.Second,
	)
}

func TestSyncOfferWritesParticipantOffers(t *testing.T) {
	store, index, clock := fake.NewStore(), fake.NewIndex(), fake.NewClock(t1)
	seedSeller(store, "t1", participant.TenantActive, true)
	seedProduct(store, "t1", "p1")
	seedProduct(store, "outsider", "p1")
	ctx := context.Background()

	if err := indexer(store, index, clock).SyncOffer(ctx, "t1", "p1"); err != nil {
		t.Fatal(err)
	}

	doc, ok := index.Doc("t1~p1")
	if len(doc.Categories) != 1 || doc.Categories[0].Name != "Полное имя категории" {
		t.Fatalf("полное имя категории не попало в индекс: %+v", doc.Categories)
	}
	if !ok || !doc.Visible || !doc.Listed || !doc.CheckoutAvailable || doc.Price != 10000 ||
		doc.SellerSlug != "slug-t1" {
		t.Fatalf("документ: %+v", doc)
	}
	if len(doc.Assets) != 2 || doc.Assets[0] != "main" || doc.Assets[1] != "detail" {
		t.Fatal(doc.Assets)
	}
	if doc.Version != 4 {
		t.Fatalf("версия — сумма версий товара, участника и реестра: %d", doc.Version)
	}

	if err := indexer(store, index, clock).SyncOffer(ctx, "outsider", "p1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := index.Doc("outsider~p1"); ok {
		t.Fatal("товар магазина без участия в индекс не попадает")
	}

	if err := indexer(store, index, clock).SyncOffer(ctx, "t1", "missing"); err != nil {
		t.Fatalf("товара нет — синхронизировать нечего: %v", err)
	}
}

func TestSyncOfferHiddenSellerLeavesTombstone(t *testing.T) {
	store, index, clock := fake.NewStore(), fake.NewIndex(), fake.NewClock(t1)
	seedSeller(store, "t1", participant.TenantSuspended, true)
	seedProduct(store, "t1", "p1")

	if err := indexer(store, index, clock).SyncOffer(context.Background(), "t1", "p1"); err != nil {
		t.Fatal(err)
	}

	doc, ok := index.Doc("t1~~tile~p1")
	if !ok || doc.Visible || doc.Listed || doc.Name != "" || doc.Price != 0 || len(doc.Assets) != 0 {
		t.Fatalf("скрытое предложение — документ без карточки: %+v", doc)
	}
}

func TestSyncTenantPagesThroughProducts(t *testing.T) {
	store, index, clock := fake.NewStore(), fake.NewIndex(), fake.NewClock(t1)
	seedSeller(store, "t1", participant.TenantActive, true)
	for _, id := range []ids.ProductID{"p1", "p2", "p3", "p4", "p5"} {
		seedProduct(store, "t1", id)
	}

	if err := indexer(store, index, clock).SyncTenant(context.Background(), "t1"); err != nil {
		t.Fatal(err)
	}

	page, _ := index.Search(context.Background(), ports.OfferQuery{Limit: 10})
	if page.Total != 5 {
		t.Fatalf("все товары магазина в индексе: %d", page.Total)
	}
}

func TestStaleDocumentDoesNotOverwrite(t *testing.T) {
	store, index, clock := fake.NewStore(), fake.NewIndex(), fake.NewClock(t1)
	seedSeller(store, "t1", participant.TenantActive, true)
	seedProduct(store, "t1", "p1")
	ctx := context.Background()

	if err := indexer(store, index, clock).SyncOffer(ctx, "t1", "p1"); err != nil {
		t.Fatal(err)
	}
	stale, ok := index.Doc("t1~~tile~p1")
	if !ok {
		t.Fatal("ожидалась плитка")
	}

	p, _ := store.Participant("t1")
	p.Enabled = false
	p.Stage = participant.StageDisconnected
	p.Version = 2
	store.SeedParticipant(p)

	if err := indexer(store, index, clock).SyncOffer(ctx, "t1", "p1"); err != nil {
		t.Fatal(err)
	}

	if err := index.Put(ctx, []ports.OfferDocument{stale}); err != nil {
		t.Fatal(err)
	}

	if doc, ok := index.Doc("t1~~tile~p1"); !ok || doc.Visible {
		t.Fatal("документ, прочитанный до выключения участника, не перезаписывает свежий")
	}
}

func TestDocumentVersionIncludesSignals(t *testing.T) {
	product, _ := catalog.NewProduct(snapshot("t1", "p1", 1, t0), t0)
	product.MarkSaved()
	signals := catalog.NewSignals("t1", "p1")
	_, _ = signals.ApplyStock(catalog.StockSignal{Available: 0, At: t1}, t1)
	_, _ = signals.ApplyPrice(catalog.PriceSignal{Price: money.FromKopecks(5000), At: t1}, t1)

	tenant, _ := participant.NewTenant(
		participant.RegistryEvent{TenantID: "t1", Slug: "s", Status: participant.TenantActive, At: t0},
		t0,
	)
	owner, _ := participant.New(tenant, "Магазин", t0)
	if _, err := owner.ApplyStoreCard(
		participant.Profile{},
		participant.CardReadiness{Ready: true},
		nil,
		t0,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Enable(t0); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.ApplyShopSettings(w3IndexingDelivery, t0); err != nil {
		t.Fatal(err)
	}
	state := ports.OfferState{
		Verdict:     moderation.RestoreVerdict(moderation.VerdictState{Status: moderation.Allowed, Version: 1}),
		Product:     product,
		Signals:     signals,
		Participant: owner,
		Tenant:      tenant,
	}

	doc, ok := offerview.Document(state)
	if !ok || doc.Version != 5 || doc.Price != 10000 || doc.InStock || !doc.Visible || !doc.CheckoutAvailable {
		t.Fatalf("документ: %+v", doc)
	}
	if !doc.UpdatedAt.Equal(t1) {
		t.Fatalf("время обновления — самое позднее из товара и сигналов: %s", doc.UpdatedAt)
	}
}

func TestRebuildCreatesGenerationAndCatchesUp(t *testing.T) {
	store, index, clock := fake.NewStore(), fake.NewIndex(), fake.NewClock(t1)
	seedSeller(store, "t1", participant.TenantActive, true)
	seedSeller(store, "t2", participant.TenantActive, false)
	seedProduct(store, "t1", "p1")
	seedProduct(store, "t1", "p2")
	seedProduct(store, "t1", "p3")
	seedProduct(store, "t2", "p1")
	seedProduct(store, "outsider", "p1")
	ctx := context.Background()

	if err := index.Put(ctx, []ports.OfferDocument{
		{
			ID:        "garbage~x",
			Listed:    true,
			Visible:   true,
			Price:     money.FromKopecks(0).Kopecks(),
			BasePrice: money.FromKopecks(0).Kopecks(),
		},
	}); err != nil {
		t.Fatal(err)
	}

	result, err := indexer(store, index, clock).Rebuild(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if result.Indexed != 4 || index.Active() != result.Generation {
		t.Fatalf("перестроение: %+v, рабочее %s", result, index.Active())
	}
	if _, ok := index.Doc("garbage~x"); ok {
		t.Fatal("прежнее поколение удалено")
	}
	if doc, _ := index.Doc("t2~p1"); doc.Visible {
		t.Fatal("выключенный участник — документ без карточки")
	}
	if result.CaughtUp != 0 {
		t.Fatalf("изменения до начала пересборки уже в основном обходе: %+v", result)
	}

	clock.Advance(time.Hour)
	result, err = indexer(store, index, clock).Rebuild(ctx)
	if err != nil || result.CaughtUp != 0 {
		t.Fatalf("без изменений догонять нечего: %+v, %v", result, err)
	}
}

func TestMaintainBuildsMissingIndex(t *testing.T) {
	store, index, clock := fake.NewStore(), fake.NewIndex(), fake.NewClock(t1)
	seedSeller(store, "t1", participant.TenantActive, true)
	seedProduct(store, "t1", "p1")
	ctx := context.Background()

	built, err := indexer(store, index, clock).Maintain(ctx)
	if err != nil || !built {
		t.Fatalf("нет индекса — фоновая проверка собирает его: %v, %v", built, err)
	}
	if _, ok := index.Doc("t1~p1"); !ok {
		t.Fatal("документ после сборки")
	}

	built, err = indexer(store, index, clock).Maintain(ctx)
	if err != nil || built {
		t.Fatalf("есть индекс — не трогается: %v, %v", built, err)
	}
}

func TestMaintainLeavesMissingIndexToLockOwner(t *testing.T) {
	store, index, clock := fake.NewStore(), fake.NewIndex(), fake.NewClock(t1)
	seedSeller(store, "t1", participant.TenantActive, true)
	seedProduct(store, "t1", "p1")
	lock := &fake.IndexRebuildLock{}
	replica := appcatalog.NewIndexer(fake.EmptyItemCatalog{}, store, index, clock, 2, lock, nil, 30*time.Second)

	// Соседняя реплика держит блокировку сборки.
	err := lock.WithLock(context.Background(), func(ctx context.Context) error {
		built, err := replica.Maintain(ctx)
		if built {
			t.Fatal("реплика без блокировки не строит вторую копию")
		}
		return err
	})
	if !errors.Is(err, ports.ErrRebuildBusy) {
		t.Fatalf("сборку ведёт сосед, реплика не ждёт: %v", err)
	}
	if exists, _ := index.Exists(context.Background()); exists {
		t.Fatal("занятая блокировка не начинает сборку")
	}
}

func TestHandleTask(t *testing.T) {
	store, index, clock := fake.NewStore(), fake.NewIndex(), fake.NewClock(t1)
	seedSeller(store, "t1", participant.TenantActive, true)
	seedProduct(store, "t1", "p1")
	ctx := context.Background()
	idx := indexer(store, index, clock)

	if err := idx.HandleTask(ctx, taskOf(ports.SyncOfferTask("t1", "p1", t1))); err != nil {
		t.Fatal(err)
	}
	if _, ok := index.Doc("t1~p1"); !ok {
		t.Fatal("задача предложения выполнена")
	}
	tenantTask := taskOf(ports.SyncTenantTask("t1", t1))
	if err := idx.HandleTask(ctx, tenantTask); err != nil {
		t.Fatal(err)
	}

	mismatch, _ := json.Marshal(map[string]string{"tenantId": "t2", "productId": "p1"})
	err := idx.HandleTask(ctx, ports.Task{Kind: ports.TaskSyncOffer, TenantID: "t1", Payload: mismatch})
	if !errors.Is(err, appcatalog.ErrInvalidTask) {
		t.Fatalf("магазин задачи не совпадает: получено %v", err)
	}

	err = idx.HandleTask(ctx, ports.Task{Kind: ports.TaskSyncOffer, TenantID: "t1", Payload: []byte("{")})
	if !errors.Is(err, appcatalog.ErrInvalidTask) {
		t.Fatalf("повреждённая задача: получено %v", err)
	}

	tenantTask.Kind = "other"

	err = idx.HandleTask(ctx, tenantTask)
	if !errors.Is(err, appcatalog.ErrInvalidTask) {
		t.Fatalf("неизвестная задача: получено %v", err)
	}
}

func TestSyncOfferPropagatesIndexFailure(t *testing.T) {
	store, index, clock := fake.NewStore(), fake.NewIndex(), fake.NewClock(t1)
	seedSeller(store, "t1", participant.TenantActive, true)
	seedProduct(store, "t1", "p1")
	index.FailPut = errors.New("кластер недоступен")

	if err := indexer(store, index, clock).SyncOffer(context.Background(), "t1", "p1"); err == nil {
		t.Fatal("сбой индекса возвращается, задача уйдёт на повтор")
	}
}

// taskOf — задача outbox в том виде, в каком её отдаёт очередь.
func taskOf(task ports.NewTask) ports.Task {
	return ports.Task{
		Kind:     task.Kind,
		TenantID: task.TenantID,
		Payload:  task.Payload,
	}
}

func TestProjectionContinuesWhileBrandRegistryIsUnavailable(t *testing.T) {
	store, index, clock := fake.NewStore(), fake.NewIndex(), fake.NewClock(t1)
	seedSeller(store, "t1", participant.TenantActive, true)
	store.SeedTaxonomy(taxonomy.Definition{
		Version:    1,
		Categories: []taxonomy.Category{{ID: "c1", Schema: "s1"}},
		Attributes: []taxonomy.Attribute{
			{Code: "brand", Type: "string", Dictionary: "brand"},
			{Code: "part_number", Type: "string"},
		},
		Schemas: map[string]taxonomy.Schema{
			"s1": {
				Attributes: []string{"brand", "part_number"},
				Identity:   &taxonomy.SchemaIdentity{Model: []string{"brand", "part_number"}},
			},
		},
	})
	snap := snapshot("t1", "p1", 1, t0)
	snap.Card.Publication.Attributes = map[string]json.RawMessage{
		"brand":       json.RawMessage(`"Unavailable"`),
		"part_number": json.RawMessage(`"A1"`),
	}
	product, err := catalog.NewProduct(snap, t0)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Do(context.Background(), func(ctx context.Context, tx ports.Tx) error {
		return tx.Products().Save(ctx, product)
	}); err != nil {
		t.Fatal(err)
	}
	resolver := &unavailableBrandResolver{started: make(chan struct{})}
	indexer := appcatalog.NewIndexer(
		fake.EmptyItemCatalog{},
		store,
		index,
		clock,
		1,
		&fake.IndexRebuildLock{},
		appcatalog.NewVariantKeys(resolver, resolver),
		30*time.Second,
	)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- indexer.SyncOffer(ctx, "t1", "p1")
	}()
	<-resolver.started

	// Пока индексатор ждёт реестр, проекция обрабатывает следующее событие.
	projectionCtx, stop := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer stop()
	snap.Revision = 2
	projector := appcatalog.NewProjector(store, clock, nil, "https://bucket.example")
	if err := projector.ApplyProduct(projectionCtx, productEvent("next", snap)); err != nil {
		t.Fatal(err)
	}
	if state, _ := store.Product("t1", "p1"); state.Revision != 2 {
		t.Fatal("проекция ждёт реестр вместо сохранения события")
	}
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestStoreCardRefreshCoalescing(t *testing.T) {
	store, index, clock := fake.NewStore(), fake.NewIndex(), fake.NewClock(t1)
	seedSeller(store, "t1", participant.TenantActive, true)
	seedProduct(store, "t1", "p1")
	ctx := context.Background()
	refreshAt := clock.Now().Add(30 * time.Second)
	service := indexer(store, index, clock)
	if err := service.SyncTenant(ctx, "t1"); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)
	if err := service.SyncTenant(ctx, "t1"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Rebuild(ctx); err != nil {
		t.Fatal(err)
	}
	assertTask := func(want time.Time) {
		t.Helper()
		count := 0
		for _, row := range store.OutboxRows() {
			if row.Kind == ports.TaskStoreCard {
				count++
				if !row.NextAt.Equal(want) {
					t.Fatalf("время задачи: %v, нужно %v", row.NextAt, want)
				}
			}
		}
		if count != 1 {
			t.Fatalf("задач пересчёта: %d", count)
		}
	}
	assertTask(refreshAt)
	if err := store.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return tx.Outbox().Enqueue(ctx, ports.StoreCardTask("t1", clock.Now()))
	}); err != nil {
		t.Fatal(err)
	}
	assertTask(clock.Now())
}

func TestTenantSyncTaskYieldsAndResumesAfterOnePage(t *testing.T) {
	store, index, clock := fake.NewStore(), fake.NewIndex(), fake.NewClock(t1)
	seedSeller(store, "t1", participant.TenantActive, true)
	for _, id := range []ids.ProductID{"p1", "p2", "p3", "p4", "p5"} {
		seedProduct(store, "t1", id)
	}
	idx := indexer(store, index, clock)
	task := taskOf(ports.SyncTenantTask("t1", t1))
	task.ID = 10
	for pass := 1; pass <= 3; pass++ {
		if err := idx.HandleTask(context.Background(), task); err != nil {
			t.Fatal(err)
		}
		page, _ := index.Search(context.Background(), ports.OfferQuery{Limit: 10})
		if page.Total != min(2*pass, 5) {
			t.Fatal("обработчик должен индексировать одну порцию", pass, page.Total)
		}
		for _, row := range store.OutboxRows() {
			if row.Kind == ports.TaskSyncTenant {
				task = ports.Task{ID: row.ID, Kind: row.Kind, TenantID: row.TenantID, Payload: row.Payload}
			}
		}
	}
}
