//go:build integration

package searchapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/messaging"
	appmoderation "github.com/proshop-app/proshop-marketplace/internal/application/moderation"
	appparticipant "github.com/proshop-app/proshop-marketplace/internal/application/participant"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	apptaxonomy "github.com/proshop-app/proshop-marketplace/internal/application/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/pgtest"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

type indexRecoveryProbe struct {
	ports.OfferIndex
	before func([]ports.OfferDocument) error
}

type heldIndexActivation struct {
	*fake.Index
	entered  chan struct{}
	release  chan struct{}
	replyErr error
}

type activationWriter struct {
	tenant    ids.TenantID
	projector *appcatalog.Projector
}

type indexSkipCounts map[string]int

func (s indexSkipCounts) ObserveIndexSkips(phase string, count int) {
	s[phase] += count
}

func (x indexRecoveryProbe) PutGeneration(
	ctx context.Context,
	generation string,
	docs []ports.OfferDocument,
) error {
	if err := x.before(docs); err != nil {
		return err
	}
	return x.OfferIndex.PutGeneration(ctx, generation, rejectOneDocument(docs))
}

func (x indexRecoveryProbe) Put(ctx context.Context, docs []ports.OfferDocument) error {
	if err := x.before(docs); err != nil {
		return err
	}
	return x.OfferIndex.Put(ctx, rejectOneDocument(docs))
}

// Замена на границе адаптера проверяет реальный HTTP-отказ валидации поиска.
func rejectOneDocument(docs []ports.OfferDocument) []ports.OfferDocument {
	for n, doc := range docs {
		if doc.ProductID == ports.TileDocumentPrefix+"p02" && doc.Visible && len(doc.Tile.Members) == 1 {
			changed := slices.Clone(docs)
			tile := *doc.Tile
			tile.Members = slices.Clone(tile.Members)
			tile.Members[0].Name = ""
			changed[n].Tile = &tile
			return changed
		}
	}
	return docs
}

func (x heldIndexActivation) Activate(ctx context.Context, generation string) error {
	close(x.entered)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-x.release:
		if err := x.Index.Activate(ctx, generation); err != nil {
			return err
		}
		return x.replyErr
	}
}

func TestIndexActivationLeavesCatalogWritesAvailable(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool := pgtest.Pool(t)
	uow := postgres.NewUnitOfWork(pool)
	clock := fake.NewClock(time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC))
	identity := &fake.IDs{}
	seedIndexRecoveryCatalog(t, uow, clock, identity)
	lostReply := errors.New("ответ активации потерян")
	index := heldIndexActivation{
		Index:    fake.NewIndex(),
		entered:  make(chan struct{}),
		release:  make(chan struct{}),
		replyErr: lostReply,
	}
	lock := postgres.NewIndexRebuildLock(postgres.DirectSessionsOf(pool))
	indexer := appcatalog.NewIndexer(uow, index, clock, 100, lock, nil, time.Minute)
	finished := make(chan struct{})
	var rebuildErr error
	go func() {
		defer close(finished)
		_, rebuildErr = indexer.Rebuild(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-finished
	})
	select {
	case <-index.entered:
	case <-finished:
		t.Fatalf("пересборка завершилась до активации: %v", rebuildErr)
	}

	replicas := writeDuringIndexActivation(ctx, t, pool, uow, clock, identity)
	close(index.release)
	<-finished
	if !errors.Is(rebuildErr, lostReply) || index.Active() == "" {
		t.Fatalf("поколение не переключилось перед потерей ответа: %v", rebuildErr)
	}
	if rebuilt, err := indexer.Maintain(ctx); err != nil || rebuilt {
		t.Fatalf("рабочее поколение требует нового обхода: %v, %v", rebuilt, err)
	}
	event := appcatalog.ProductEvent{Snapshot: recoverySnapshot("p41", clock.Now())}
	if err := replicas[0].projector.ApplyProduct(ctx, event); err != nil {
		t.Fatal(err)
	}
	if err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		for _, epoch := range []ports.JournalEpoch{ports.JournalMain, ports.JournalTail} {
			keys, err := tx.OfferIndexWork().Journal(ctx, index.Active(), epoch, 1)
			if err != nil || len(keys) != 0 {
				return fmt.Errorf("журнал после переключения открыт: %v, %w", keys, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func writeDuringIndexActivation(
	ctx context.Context, t *testing.T, pool *pgxpool.Pool, uow ports.UnitOfWork, clock *fake.Clock, identity *fake.IDs,
) []activationWriter {
	t.Helper()
	var replicas []activationWriter
	for _, tenant := range []ids.TenantID{"t1", "t2", "t3"} {
		if tenant != "t1" {
			seedIndexRecoverySeller(t, uow, clock, tenant)
		}
		writerPool, err := pgxpool.NewWithConfig(ctx, pool.Config())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(writerPool.Close)
		replica := postgres.NewUnitOfWork(writerPool)
		moderation := appmoderation.NewService(replica, clock, identity, appmoderation.Config{ProbationOffers: 50})
		replicas = append(replicas, activationWriter{
			tenant:    tenant,
			projector: appcatalog.NewProjector(replica, clock, moderation),
		})
	}
	// Активация ждёт на канале, пока все независимые записи не завершатся.
	var writers sync.WaitGroup
	failures := make(chan error, 60)
	for _, replica := range replicas {
		writers.Add(1)
		go func() {
			defer writers.Done()
			for n := range 20 {
				key := ids.ProductID(fmt.Sprintf("p%d", n+21))
				snapshot := recoverySnapshot(key, clock.Now())
				snapshot.TenantID = replica.tenant
				failures <- replica.projector.ApplyProduct(ctx, appcatalog.ProductEvent{Snapshot: snapshot})
			}
		}()
	}
	writers.Wait()
	close(failures)
	successful := 0
	for err := range failures {
		if err != nil {
			t.Error(err)
		} else {
			successful++
		}
	}
	t.Logf("до подтверждения переключения зафиксировано %d из 60 изменений на трёх пулах", successful)
	return replicas
}

func TestIndexRecoveryWithSearch(t *testing.T) {
	address := os.Getenv("TEST_INDEX_RECOVERY_SEARCH_API_URL")
	if address == "" {
		t.Skip("нужен отдельный процесс поиска в TEST_INDEX_RECOVERY_SEARCH_API_URL")
	}
	if address == os.Getenv("TEST_SEARCH_API_URL") {
		t.Fatal("поиск для восстановления должен иметь собственное поколение")
	}
	t.Setenv("TEST_SEARCH_API_URL", address)
	index := testSearchIndex(t)
	ctx := context.Background()
	pool := pgtest.Pool(t)
	uow := postgres.NewUnitOfWork(pool)
	past := fake.NewClock(time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC))
	identity := &fake.IDs{}
	seedIndexRecoveryCatalog(t, uow, past, identity)
	clock := fake.NewClock(past.Now().Add(time.Hour))
	lock := postgres.NewIndexRebuildLock(postgres.DirectSessionsOf(pool))
	skips := indexSkipCounts{}
	unavailable := errors.New("поиск временно недоступен")
	var attempts []string
	failed := false
	probe := indexRecoveryProbe{
		OfferIndex: index,
		before: func(docs []ports.OfferDocument) error {
			attempts = append(attempts, docs[0].ProductID)
			if docs[0].ProductID == ports.TileDocumentPrefix+"p11" && !failed {
				failed = true
				return unavailable
			}
			return nil
		},
	}
	makeIndexer := func() *appcatalog.Indexer {
		indexer := appcatalog.NewIndexer(postgres.NewUnitOfWork(pool), probe, clock, 10, lock, nil, time.Minute)
		indexer.SetSkipObserver(skips)
		return indexer
	}
	first, err := makeIndexer().Rebuild(ctx)
	if !errors.Is(err, unavailable) || first.Indexed != 9 || first.Skipped != 1 {
		t.Fatalf("первая страница не подтверждена: %+v, %v", first, err)
	}
	attempts = nil
	replica := makeIndexer()
	result, err := replica.Rebuild(ctx)
	if err != nil || result.Generation != first.Generation || result.Indexed != 19 || result.Skipped != 1 ||
		skips["rebuild"] != 1 || !slices.Equal(attempts, []string{"~tile~p11"}) {
		t.Fatalf("повтор пересборки: %+v, вызовы %v, метрика %v, ошибка %v", result, attempts, skips, err)
	}
	page, err := index.Search(ctx, ports.OfferQuery{Limit: 20})
	if err != nil || page.Total != 19 {
		t.Fatalf("выдача после пересборки: %d, %v", page.Total, err)
	}

	dispatcher := checkOrdinaryTenantContinuation(ctx, t, pool, uow, clock, replica, skips, &attempts)
	checkVisibilityContinuations(ctx, t, pool, uow, clock, identity, replica, &attempts)
	checkTenantRecoveryFinal(ctx, t, clock, dispatcher, index, &attempts)
}

func checkOrdinaryTenantContinuation(
	ctx context.Context, t *testing.T, pool *pgxpool.Pool, uow ports.UnitOfWork, clock *fake.Clock,
	replica *appcatalog.Indexer, skips indexSkipCounts, attempts *[]string,
) *messaging.Dispatcher {
	t.Helper()
	if err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return tx.Outbox().Enqueue(ctx, appcatalog.SyncTenantTask("t1", clock.Now()))
	}); err != nil {
		t.Fatal(err)
	}
	dispatcher := messaging.NewDispatcher(
		postgres.NewTaskQueue(postgres.Single(pool)),
		clock,
		messaging.DispatcherConfig{
			Kinds:        []string{appcatalog.TaskSyncTenant},
			OrderedKinds: []string{appcatalog.TaskSyncTenant},
			Batch:        10,
			PerTenant:    10,
			Lease:        time.Minute,
		},
		map[string]messaging.Handler{appcatalog.TaskSyncTenant: replica.HandleTask},
	)
	*attempts = nil
	runTenantIndexPage(t, dispatcher, clock)
	if skips["tenant"] != 1 {
		t.Fatalf("нет пропуска отклонённого предложения: %v", skips)
	}
	return dispatcher
}

func checkVisibilityContinuations(
	ctx context.Context, t *testing.T, pool *pgxpool.Pool, uow ports.UnitOfWork, clock *fake.Clock,
	identity *fake.IDs, replica *appcatalog.Indexer, attempts *[]string,
) {
	t.Helper()
	registry := appparticipant.NewRegistry(uow, clock, identity)
	statuses := []participant.TenantStatus{
		participant.TenantSuspended,
		participant.TenantActive,
		participant.TenantSuspended,
		participant.TenantActive,
		participant.TenantSuspended,
	}
	for n, status := range statuses {
		clock.Advance(time.Second)
		event := appparticipant.RegistryEvent{
			EventID: fmt.Sprintf("registry:%d", n),
			Event: participant.RegistryEvent{
				TenantID: "t1",
				Slug:     "t1",
				Status:   status,
				At:       clock.Now(),
			},
		}
		if err := registry.Apply(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	visibility := visibilityDispatcher(postgres.NewTaskQueue(postgres.Single(pool)), clock, replica)
	if err := runVisibilityPage(ctx, visibility, appcatalog.TaskShopVisibility); err != nil {
		t.Fatal(err)
	}
	// Двадцать плиток обрабатываются двумя задачами по десять.
	*attempts = nil
	for range 2 {
		outcomes, _, _, err := visibility.RunWork(ctx, []string{appcatalog.TaskShopVisibilitySweep})
		if err != nil {
			t.Fatal(err)
		}
		for _, outcome := range outcomes {
			if outcome.Err != nil {
				t.Fatal(outcome.Err)
			}
		}
	}
	if want := []string{"~tile~p01", "~tile~p11"}; !slices.Equal(*attempts, want) {
		t.Fatalf("публикация видимости: вызовы %v, ожидалось %v", *attempts, want)
	}
	if outcomes, _, _, err := visibility.RunWork(ctx, nil); err != nil || len(outcomes) != 0 {
		t.Fatalf("изменения видимости не склеились: %v, %v", outcomes, err)
	}
}

func checkTenantRecoveryFinal(
	ctx context.Context, t *testing.T, clock *fake.Clock, dispatcher *messaging.Dispatcher,
	index ports.OfferIndex, attempts *[]string,
) {
	t.Helper()
	*attempts = nil
	for range 5 {
		runTenantIndexPage(t, dispatcher, clock)
	}
	if want := []string{"~tile~p11", "~tile~p01", "~tile~p11"}; !slices.Equal(*attempts, want) {
		t.Fatalf("индексация магазина: вызовы %v, ожидалось %v", *attempts, want)
	}
	outcomes, _, _, err := dispatcher.RunWork(ctx, nil)
	if err != nil || len(outcomes) != 0 {
		t.Fatalf("лишние продолжения: %v, %v", outcomes, err)
	}
	page, err := index.Search(ctx, ports.OfferQuery{Limit: 20})
	if err != nil || page.Total != 0 {
		t.Fatalf("отключённый магазин в выдаче: %d, %v", page.Total, err)
	}
}

func runTenantIndexPage(t *testing.T, dispatcher *messaging.Dispatcher, clock *fake.Clock) {
	t.Helper()
	for range 10 {
		outcomes, _, _, err := dispatcher.RunWork(context.Background(), nil)
		if err != nil || len(outcomes) != 1 {
			t.Fatalf("страница магазина: %+v, %v", outcomes, err)
		}
		if outcomes[0].Err == nil {
			return
		}
		if !errors.Is(outcomes[0].Err, ports.ErrOfferCapacity) {
			t.Fatal(outcomes[0].Err)
		}
		// После активации поиск асинхронно получает статистику нового поколения.
		clock.Advance(time.Hour)
	}
	t.Fatal("поиск не подтвердил запись после расчёта ёмкости")
}

func seedIndexRecoveryCatalog(t *testing.T, uow ports.UnitOfWork, clock ports.Clock, identity *fake.IDs) {
	t.Helper()
	seedIndexRecoveryCatalogSize(t, uow, clock, identity, 20)
}

func seedIndexRecoveryCatalogSize(
	t *testing.T, uow ports.UnitOfWork, clock ports.Clock, identity *fake.IDs, size int,
) {
	t.Helper()
	ctx := context.Background()
	_, err := apptaxonomy.NewService(uow, clock, nil).Apply(ctx, taxonomy.Release{
		Checksum: strings.Repeat("a", 64),
		Version:  1,
		Attributes: []taxonomy.Attribute{
			{Code: "a1", Name: "Атрибут", Type: "string"},
		},
		Schemas: map[string]taxonomy.Schema{"s1": {Attributes: []string{"a1"}}},
		Categories: []taxonomy.Category{
			{ID: "c1", Slug: "c1", Name: "Категория", Schema: "s1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	seedIndexRecoverySeller(t, uow, clock, "t1")
	moderation := appmoderation.NewService(uow, clock, identity, appmoderation.Config{ProbationOffers: 50})
	projector := appcatalog.NewProjector(uow, clock, moderation)
	for first := 1; first <= size; first += 100 {
		last := min(first+99, size)
		events := make([]appcatalog.ProductEvent, 0, last-first+1)
		for n := first; n <= last; n++ {
			product := ids.ProductID(fmt.Sprintf("p%02d", n))
			events = append(events, appcatalog.ProductEvent{Snapshot: recoverySnapshot(product, clock.Now())})
		}
		if err := projector.ApplyProducts(ctx, events); err != nil {
			t.Fatal(err)
		}
	}
}

func seedIndexRecoverySeller(t *testing.T, uow ports.UnitOfWork, clock ports.Clock, id ids.TenantID) {
	t.Helper()
	ctx := context.Background()
	err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		event := participant.RegistryEvent{
			TenantID: id,
			Slug:     string(id),
			Status:   participant.TenantActive,
			At:       clock.Now(),
		}
		tenant, err := participant.NewTenant(event, clock.Now())
		if err != nil {
			return err
		}
		seller, err := participant.New(tenant, "Магазин", clock.Now())
		if err != nil {
			return err
		}
		readiness := participant.CardReadiness{Ready: true}
		if _, err := seller.ApplyStoreCard(participant.Profile{}, readiness, nil, clock.Now()); err != nil {
			return err
		}
		if _, err := seller.ApplyShopSettings(w3PipelineIntegrationDelivery, clock.Now()); err != nil {
			return err
		}
		if _, err := seller.SetTrust(participant.Trusted, clock.Now()); err != nil {
			return err
		}
		if _, err := seller.Enable(clock.Now()); err != nil {
			return err
		}
		if err := tx.Registry().Save(ctx, tenant); err != nil {
			return err
		}
		return tx.Participants().Add(ctx, seller)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func recoverySnapshot(product ids.ProductID, at time.Time) catalog.Snapshot {
	return catalog.Snapshot{
		TenantID:  "t1",
		ProductID: product,
		Revision:  1,
		At:        at,
		Available: 2,
		HasPrice:  true,
		Price:     money.FromKopecks(100),
		BasePrice: money.FromKopecks(100),
		Card: catalog.Card{
			Name:    "Товар",
			Visible: true,
			Marketplace: &taxonomy.Card{
				CategoryID: "c1",
				Published:  true,
				Attributes: map[string]json.RawMessage{"a1": json.RawMessage(`"Значение"`)},
			},
		},
	}
}
