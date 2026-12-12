//go:build integration

package searchapi_test

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/messaging"
	appmoderation "github.com/proshop-app/proshop-marketplace/internal/application/moderation"
	appparticipant "github.com/proshop-app/proshop-marketplace/internal/application/participant"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/httpclient"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/pgtest"
)

type delayedShopVisibility struct {
	ports.OfferIndex
	entered    chan struct{}
	release    chan struct{}
	rejectPuts bool
}

type visibilityRebuildProbe struct {
	ports.OfferIndex
	after func([]ports.OfferDocument)
}

func (x visibilityRebuildProbe) PutGeneration(
	ctx context.Context,
	generation string,
	docs []ports.OfferDocument,
) error {
	if err := x.OfferIndex.PutGeneration(ctx, generation, docs); err != nil {
		return err
	}
	x.after(docs)
	return nil
}

func (x delayedShopVisibility) Put(ctx context.Context, docs []ports.OfferDocument) error {
	if x.rejectPuts {
		return fmt.Errorf("запись плиток началась в задаче сигнала")
	}
	return x.OfferIndex.Put(ctx, docs)
}

func (x delayedShopVisibility) SetShopVisibility(ctx context.Context, change ports.ShopOfferVisibility) error {
	if change.Hidden && x.entered != nil {
		close(x.entered)
		select {
		case <-x.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return x.OfferIndex.SetShopVisibility(ctx, change)
}

func TestHiddenShopDisappearsAfterVisibilityPublication(t *testing.T) {
	index := testSearchIndex(t)
	ctx := context.Background()
	pool := pgtest.Pool(t)
	uow := postgres.NewUnitOfWork(pool)
	clock := fake.NewClock(time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC))
	identity := &fake.IDs{}
	lock := core.NewIndexRebuildLock(core.DirectSessionsOf(pool))
	count := 10
	if value := os.Getenv("TEST_VISIBILITY_CATALOG_SIZE"); value != "" {
		var err error
		count, err = strconv.Atoi(value)
		if err != nil || count < 1 {
			t.Fatalf("размер каталога для проверки: %q", value)
		}
	}
	late := seedShopVisibility(ctx, t, uow, clock, identity, index, lock, count)
	query := ports.OfferQuery{TenantIDs: []string{"t1"}, Limit: 20}
	healthy := ports.OfferQuery{TenantIDs: []string{"t2"}, Limit: 20}
	replicas, addresses := visibilityReplicas(t)
	for replica, reader := range replicas {
		checkReplicaVisibility(ctx, t, replica, reader, query, count)
		checkReplicaVisibility(ctx, t, replica, reader, healthy, 1)
		checkReplicaVisibility(ctx, t, replica, reader, healthy, 1)
	}

	trace := &journalSQLTrace{}
	observedPool := indexTracedPool(t, pool, trace)
	observed := postgres.NewUnitOfWork(observedPool)
	service := appparticipant.NewService(observed, clock, identity)
	started := time.Now()
	if _, err := service.Disable(ctx, "t1", participant.Decision{Note: "Проверка"}); err != nil {
		t.Fatal(err)
	}
	disableTime, disableSQL := time.Since(started), trace.statements
	trace.statements = 0
	publisher := delayedShopVisibility{OfferIndex: index, rejectPuts: true}
	indexer := appcatalog.NewIndexer(fake.EmptyItemCatalog{}, observed, publisher, clock, 7, lock, nil, time.Minute)
	dispatcher := visibilityDispatcher(postgres.NewTaskQueue(core.Single(observedPool)), clock, indexer)
	started = time.Now()
	if err := runVisibilityPage(ctx, dispatcher, ports.TaskShopVisibility); err != nil {
		t.Fatal(err)
	}
	t.Logf(
		"%d плиток: Disable %s (%d SQL), сигнал %s (%d SQL), до уборки",
		count,
		disableTime,
		disableSQL,
		time.Since(started),
		trace.statements,
	)
	for replica, reader := range replicas {
		checkReplicaVisibility(ctx, t, replica, reader, query, 0)
		checkHealthyVisibilityCache(ctx, t, replica, reader, healthy, addresses)
	}
	indexer = appcatalog.NewIndexer(fake.EmptyItemCatalog{}, observed, index, clock, 7, lock, nil, time.Minute)
	dispatcher = visibilityDispatcher(postgres.NewTaskQueue(core.Single(observedPool)), clock, indexer)
	if err := runVisibilityPage(ctx, dispatcher, ports.TaskShopVisibilitySweep); err != nil {
		t.Fatal(err)
	}
	t.Log("после первой страницы уборки")
	for replica, reader := range replicas {
		checkHealthyVisibilityCache(ctx, t, replica, reader, healthy, addresses)
	}
	checkHiddenShopRemainsInvisible(ctx, t, index, late, query)
}

func checkHealthyVisibilityCache(
	ctx context.Context, t *testing.T, replica int, reader ports.OfferIndex, query ports.OfferQuery,
	addresses []string,
) {
	t.Helper()
	if len(addresses) == 0 {
		checkReplicaVisibility(ctx, t, replica, reader, query, 1)
		return
	}
	hits := visibilityCacheHits(t, addresses[replica])
	checkReplicaVisibility(ctx, t, replica, reader, query, 1)
	next := visibilityCacheHits(t, addresses[replica])
	if next != hits+1 {
		t.Fatalf("реплика %d: попадания кэша %d → %d, ожидалось +1", replica+1, hits, next)
	}
	t.Logf("реплика %d: попадания кэша здорового магазина %d → %d", replica+1, hits, next)
}

func visibilityReplicas(t *testing.T) ([]ports.OfferIndex, []string) {
	t.Helper()
	var replicas []ports.OfferIndex
	var addresses []string
	for _, address := range strings.Split(os.Getenv("TEST_SEARCH_REPLICA_URLS"), ",") {
		if address != "" {
			replicas = append(replicas, testSearchIndexAt(t, address))
			addresses = append(addresses, address)
		}
	}
	if len(replicas) == 0 {
		replicas = append(replicas, testSearchIndex(t))
	}
	return replicas, addresses
}

func visibilityCacheHits(t *testing.T, address string) int {
	t.Helper()
	client := httpclient.Internal(httpclient.Config{Conns: 1, Timeout: time.Second})
	defer client.CloseIdleConnections()
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, address+"/metrics", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	const prefix = `search_marketplace_result_cache_total{result="hit"} `
	scanner := bufio.NewScanner(response.Body)
	for scanner.Scan() {
		if value, found := strings.CutPrefix(scanner.Text(), prefix); found {
			count, err := strconv.Atoi(value)
			if err != nil {
				t.Fatal(err)
			}
			return count
		}
	}
	t.Fatalf("метрика попаданий кэша не получена, HTTP %d: %v", response.StatusCode, scanner.Err())
	return 0
}

func checkReplicaVisibility(
	ctx context.Context, t *testing.T, replica int, reader ports.OfferIndex, query ports.OfferQuery, total int,
) {
	t.Helper()
	page, err := reader.Search(ctx, query)
	if err != nil || page.Total != total || total == 0 && len(page.Items) != 0 {
		t.Fatalf("реплика %d: предложений %d, ожидалось %d, ошибка %v", replica+1, page.Total, total, err)
	}
}

func seedShopVisibility(
	ctx context.Context, t *testing.T, uow ports.UnitOfWork, clock ports.Clock, identity *fake.IDs,
	index ports.OfferIndex, lock *core.SessionLock, count int,
) ports.OfferDocument {
	t.Helper()
	seedIndexRecoveryCatalogSize(t, uow, clock, identity, count)
	seedIndexRecoverySeller(t, uow, clock, "t2")
	moderation := appmoderation.NewService(uow, clock, identity, appmoderation.Config{ProbationOffers: 50})
	projector := appcatalog.NewProjector(uow, clock, moderation, "https://bucket.example")
	snapshot := recoverySnapshot("p01", clock.Now())
	snapshot.TenantID = "t2"
	if err := projector.ApplyProduct(ctx, appcatalog.ProductEvent{Snapshot: snapshot}); err != nil {
		t.Fatal(err)
	}
	var late ports.OfferDocument
	recorder := visibilityRebuildProbe{OfferIndex: index, after: recordTile(&late, "p01")}
	if _, err := appcatalog.NewIndexer(
		fake.EmptyItemCatalog{},
		uow,
		recorder,
		clock,
		175,
		lock,
		nil,
		time.Minute,
	).Rebuild(ctx); err != nil {
		t.Fatal(err)
	}
	if !late.Visible || late.Version == 0 {
		t.Fatal("нет снимка исходной плитки")
	}
	return late
}

func checkHiddenShopRemainsInvisible(
	ctx context.Context, t *testing.T, index ports.OfferIndex, late ports.OfferDocument, query ports.OfferQuery,
) {
	t.Helper()
	if err := index.Put(ctx, []ports.OfferDocument{late}); err != nil {
		t.Fatal(err)
	}
	page, err := index.Search(ctx, query)
	t.Logf("после публикации и поздней записи: %d предложений, ошибка %v", page.Total, err)
	if err != nil || page.Total != 0 {
		t.Fatalf("покупатель видит предложения отключённого магазина: %d, %v", page.Total, err)
	}
	if _, found, err := index.Get(ctx, "t1~p01"); err != nil || found {
		t.Fatalf("карточка скрытого магазина: found=%v, ошибка %v", found, err)
	}
	global, err := index.Search(ctx, ports.OfferQuery{Limit: 30})
	if err != nil || global.Total != 1 || len(global.Items) != 1 || global.Items[0].TenantID != "t2" {
		t.Fatalf("общая выдача после публикации: %d, %v", global.Total, err)
	}

	facets, err := index.Search(ctx, ports.OfferQuery{
		Limit:          30,
		PriceHistogram: true,
		FacetKeys:      []string{"price"},
	})
	if err != nil {
		t.Fatal(err)
	}
	buckets := 0
	for _, facet := range facets.Facets {
		for _, bucket := range facet.Buckets {
			buckets += bucket.Count
		}
	}
	if buckets != 1 {
		t.Fatalf("гистограмма учитывает %d предложений вместо одного", buckets)
	}
}

func TestLateShopVisibilityPublicationDoesNotHideReenabledShop(t *testing.T) {
	index := testSearchIndex(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pool := pgtest.Pool(t)
	uow := postgres.NewUnitOfWork(pool)
	clock := fake.NewClock(time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC))
	identity := &fake.IDs{}
	seedIndexRecoveryCatalog(t, uow, clock, identity)
	lock := core.NewIndexRebuildLock(core.DirectSessionsOf(pool))
	worker := appcatalog.NewIndexer(fake.EmptyItemCatalog{}, uow, index, clock, 30, lock, nil, time.Minute)
	if _, err := worker.Rebuild(ctx); err != nil {
		t.Fatal(err)
	}
	delayed := delayedShopVisibility{
		OfferIndex: index,
		entered:    make(chan struct{}),
		release:    make(chan struct{}),
	}
	finished := make(chan error, 1)
	dispatcher := func(indexer *appcatalog.Indexer) *messaging.Dispatcher {
		return visibilityDispatcher(postgres.NewTaskQueue(core.Single(pool)), clock, indexer)
	}
	service := appparticipant.NewService(uow, clock, identity)
	decision := participant.Decision{Note: "Проверка"}
	if _, err := service.Disable(ctx, "t1", decision); err != nil {
		t.Fatal(err)
	}
	first := appcatalog.NewIndexer(fake.EmptyItemCatalog{}, uow, delayed, clock, 30, lock, nil, time.Minute)
	go func() { finished <- runVisibilityPage(ctx, dispatcher(first), ports.TaskShopVisibility) }()
	select {
	case <-delayed.entered:
	case err := <-finished:
		t.Fatalf("публикация скрытия не дошла до поиска: %v", err)
	}
	generation, err := index.NewGeneration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)
	if _, err := service.Enable(ctx, "t1", decision); err != nil {
		t.Fatal(err)
	}
	var sweeps int
	const countSweeps = `SELECT count(*) FROM outbox WHERE tenant_id = 't1' AND created_at = $1
		AND kind IN ('catalog.tenant.sync', 'catalog.shop.visibility.sweep')`
	if err := pool.QueryRow(ctx, countSweeps, clock.Now()).Scan(&sweeps); err != nil || sweeps != 1 {
		t.Fatalf("обходов после Enable: %d, ошибка %v", sweeps, err)
	}
	t.Logf("Enable: %d обход", sweeps)
	if err := runVisibilityPage(ctx, dispatcher(worker), ports.TaskShopVisibilitySweep); err != nil {
		t.Fatal(err)
	}
	close(delayed.release)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if err := runVisibilityPage(ctx, dispatcher(worker), ports.TaskShopVisibilitySweep); err != nil {
		t.Fatal(err)
	}
	if err := index.Activate(ctx, generation); err != nil {
		t.Fatal(err)
	}
	query := ports.OfferQuery{TenantIDs: []string{"t1"}, Limit: 1}
	checkReplicaVisibility(ctx, t, 0, index, query, 20)
	if _, found, err := index.Get(ctx, "t1~p02"); err != nil || !found {
		t.Fatalf("карточка после запоздалого сигнала: found=%v, ошибка %v", found, err)
	}
}

func visibilityDispatcher(
	queue *postgres.TaskQueue, clock ports.Clock, indexer *appcatalog.Indexer,
) *messaging.Dispatcher {
	return messaging.NewDispatcher(
		queue,
		clock,
		messaging.DispatcherConfig{
			Kinds:     []string{ports.TaskShopVisibility, ports.TaskShopVisibilitySweep},
			Batch:     10,
			PerTenant: 10,
			Lease:     time.Minute,
		},
		map[string]messaging.Handler{
			ports.TaskShopVisibility:      indexer.PublishShopVisibility,
			ports.TaskShopVisibilitySweep: indexer.SweepShopVisibility,
		},
	)
}

func TestRebuildReplaysShopVisibilityBeforeActivation(t *testing.T) {
	index := testSearchIndex(t)
	ctx := context.Background()
	pool := pgtest.Pool(t)
	uow := postgres.NewUnitOfWork(pool)
	clock := fake.NewClock(time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC))
	seedIndexRecoveryCatalog(t, uow, clock, &fake.IDs{})

	probe := visibilityRebuildProbe{
		OfferIndex: index,
		after: func([]ports.OfferDocument) {
			// Выдача уже записана в новое поколение, задача outbox ещё не взята.
			err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
				source := ports.ShopVisibilityRegistry
				_, err := appparticipant.ScheduleShopVisibility(ctx, tx, "t1", source, false, clock.Now())
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		},
	}
	lock := core.NewIndexRebuildLock(core.DirectSessionsOf(pool))
	indexer := appcatalog.NewIndexer(fake.EmptyItemCatalog{}, uow, probe, clock, 30, lock, nil, time.Minute)
	if _, err := indexer.Rebuild(ctx); err != nil {
		t.Fatal(err)
	}
	page, err := index.Search(ctx, ports.OfferQuery{TenantIDs: []string{"t1"}, Limit: 1})
	if err != nil || page.Total != 0 {
		t.Fatalf("поколение активировано без видимости магазина: %d, %v", page.Total, err)
	}
}

func recordTile(target *ports.OfferDocument, key string) func([]ports.OfferDocument) {
	return func(docs []ports.OfferDocument) {
		for _, doc := range docs {
			if doc.TenantID == "t1" && doc.Tile != nil && doc.Tile.Key == key {
				*target = doc
				return
			}
		}
	}
}

func runVisibilityPage(ctx context.Context, dispatcher *messaging.Dispatcher, kind string) error {
	outcomes, _, _, err := dispatcher.RunWork(ctx, []string{kind})
	if err != nil {
		return err
	}
	if len(outcomes) != 1 || outcomes[0].Err != nil {
		return fmt.Errorf("публикация видимости: %+v", outcomes)
	}
	return nil
}
