//go:build integration

package searchapi_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	appmoderation "github.com/proshop-app/proshop-marketplace/internal/application/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/pgtest"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type journalIndexProbe struct {
	*fake.Index
	before  func(int)
	batches int
}

type journalSQLTrace struct {
	statements int
}

func (q *journalSQLTrace) TraceQueryStart(
	ctx context.Context,
	_ *pgx.Conn,
	data pgx.TraceQueryStartData,
) context.Context {
	switch strings.ToLower(strings.TrimSpace(data.SQL)) {
	case "begin", "commit", "rollback":
	default:
		q.statements++
	}
	return ctx
}

func (*journalSQLTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (p *journalIndexProbe) PutGeneration(ctx context.Context, generation string, docs []ports.OfferDocument) error {
	p.batches++
	if p.before != nil {
		p.before(p.batches)
	}
	return p.Index.PutGeneration(ctx, generation, docs)
}

func TestRebuildJournalTracksCommittedChangeWithOldTimestamp(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Pool(t)
	uow := postgres.NewUnitOfWork(pool)
	trace := &journalSQLTrace{}
	writerPool := indexTracedPool(t, pool, trace)
	writer := postgres.NewUnitOfWork(writerPool)
	past := fake.NewClock(time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC))
	identity := &fake.IDs{}
	seedIndexRecoveryCatalog(t, uow, past, identity)
	clock := fake.NewClock(past.Now().Add(time.Hour))
	probe := &journalIndexProbe{Index: fake.NewIndex()}
	probe.before = func(batch int) {
		if batch != 1 {
			return
		}
		moderation := appmoderation.NewService(writer, past, identity, appmoderation.Config{ProbationOffers: 50})
		projector := appcatalog.NewProjector(writer, past, moderation, "https://bucket.example")
		snapshot := recoverySnapshot("p01", past.Now())
		snapshot.Revision++
		snapshot.Card.TileKey = "p02"
		if err := projector.ApplyProduct(ctx, appcatalog.ProductEvent{Snapshot: snapshot}); err != nil {
			t.Fatal(err)
		}
	}
	lock := core.NewIndexRebuildLock(core.DirectSessionsOf(pool))
	result, err := appcatalog.NewIndexer(
		fake.EmptyItemCatalog{},
		uow,
		probe,
		clock,
		30,
		lock,
		nil,
		time.Minute,
	).Rebuild(ctx)
	if err != nil {
		t.Fatal(err)
	}
	former := ids.OfferID{Tenant: "t1", Product: ports.TileDocumentPrefix + "p01"}
	current := ids.OfferID{Tenant: "t1", Product: ports.TileDocumentPrefix + "p02"}
	oldTile, oldFound, err := probe.Get(ctx, former.String())
	if err != nil || !oldFound || oldTile.Visible {
		t.Fatalf("прежняя плитка не снята: found=%v, visible=%v, err=%v", oldFound, oldTile.Visible, err)
	}
	newTile, newFound, err := probe.Get(ctx, current.String())
	t.Logf("перенос: %d SQL, догнано плиток %d, пачек %d", trace.statements, result.CaughtUp, probe.batches)
	if err != nil || !newFound || newTile.Tile == nil || len(newTile.Tile.Members) != 2 ||
		result.CaughtUp != 2 || probe.batches != 2 {
		t.Fatalf("не перенесён полный состав плитки: %+v, found=%v, err=%v", newTile.Tile, newFound, err)
	}
}

func TestRebuildJournalKeepsChangeArrivingDuringReplay(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Pool(t)
	uow := postgres.NewUnitOfWork(pool)
	clock := fake.NewClock(time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC))
	identity := &fake.IDs{}
	seedIndexRecoveryCatalog(t, uow, clock, identity)
	moderation := appmoderation.NewService(uow, clock, identity, appmoderation.Config{ProbationOffers: 50})
	projector := appcatalog.NewProjector(uow, clock, moderation, "https://bucket.example")
	probe := &journalIndexProbe{Index: fake.NewIndex()}
	probe.before = func(batch int) {
		if batch > 2 {
			return
		}
		snapshot := recoverySnapshot("p01", clock.Now())
		snapshot.Revision += int64(batch)
		snapshot.Card.Visible = batch == 2
		snapshot.Card.Name = "Новая карточка"
		if err := projector.ApplyProduct(ctx, appcatalog.ProductEvent{Snapshot: snapshot}); err != nil {
			t.Fatal(err)
		}
	}
	lock := core.NewIndexRebuildLock(core.DirectSessionsOf(pool))
	result, err := appcatalog.NewIndexer(
		fake.EmptyItemCatalog{},
		uow,
		probe,
		clock,
		30,
		lock,
		nil,
		time.Minute,
	).Rebuild(ctx)
	if err != nil {
		t.Fatal(err)
	}
	doc, found, err := probe.Get(ctx, "t1~p01")
	if err != nil || !found || !doc.Visible || doc.Name != "Новая карточка" || result.CaughtUp != 2 {
		t.Fatalf("изменение во время проигрывания потеряно: %+v, %v, %v", result, found, err)
	}
	address, found, err := probe.GetByURL(ctx, doc.SellerSlug, doc.URL)
	if err != nil || !found || !address.Visible || address.ID != doc.ID || address.Name != doc.Name {
		t.Fatalf("адрес SKU после проигрывания журнала: %+v, %v, %v", address, found, err)
	}
}

func indexTracedPool(t *testing.T, pool *pgxpool.Pool, trace pgx.QueryTracer) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	config := pool.Config()
	config.ConnConfig.Tracer = trace
	writerPool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(writerPool.Close)
	return writerPool
}
