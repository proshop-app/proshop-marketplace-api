//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

const (
	batchProductsState = `SELECT count(*), min(revision), max(revision), min(version), max(version)
        FROM catalog_products WHERE product_id LIKE 'x%'`
	batchVerdictsState = `SELECT count(*), count(*) FILTER (WHERE jsonb_typeof(decision) = 'null')
        FROM moderation_verdicts WHERE product_id LIKE 'x%'`
	batchOutboxState  = `SELECT count(*) FROM outbox WHERE dedup_key LIKE '%~x%'`
	bumpBatchProduct  = `UPDATE catalog_products SET version = version + 10 WHERE product_id = 'xp7'`
	batchProductCount = 20
)

// Пачка снимков пишет товары, вердикты и задачи одним оператором на таблицу; конфликт версии
// любого товара откатывает всю пачку.
func TestProjectionBatchWritesAndRollsBackTogether(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	uow := postgres.NewUnitOfWork(pool)
	projector := seedProjectionIntake(ctx, t, uow, pool, 0)
	batch := func(revision int64) []appcatalog.ProductEvent {
		events := make([]appcatalog.ProductEvent, 0, batchProductCount)
		for n := range batchProductCount {
			events = append(events, intakeScaleEvent(n, revision, "x"))
		}
		return events
	}
	if err := projector.ApplyProducts(ctx, batch(1)); err != nil {
		t.Fatal(err)
	}
	assertBatchProducts(t, pool, [5]int64{batchProductCount, 1, 1, 1, 1})
	var verdicts, nullDecisions, tasks int64
	if err := pool.QueryRow(ctx, batchVerdictsState).Scan(&verdicts, &nullDecisions); err != nil {
		t.Fatal(err)
	}
	// Пустое решение пачкой — jsonb null, как у одиночного сохранения.
	if verdicts != batchProductCount || nullDecisions != batchProductCount {
		t.Fatal("вердикты пачки", verdicts, nullDecisions)
	}
	if err := pool.QueryRow(ctx, batchOutboxState).Scan(&tasks); err != nil || tasks != 2*batchProductCount {
		t.Fatal("задачи пачки", tasks, err)
	}
	if err := projector.ApplyProducts(ctx, batch(2)); err != nil {
		t.Fatal(err)
	}
	for _, revision := range []int64{1, 2} {
		if err := projector.ApplyProducts(ctx, batch(revision)); err != nil {
			t.Fatal(err)
		}
	}
	assertBatchProducts(t, pool, [5]int64{batchProductCount, 2, 2, 2, 2})
	err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		products, err := tx.Products().GetMany(ctx, batchKeys())
		if err != nil {
			return err
		}
		// Соседний процесс меняет товар между чтением и записью пачки.
		if _, err := pool.Exec(ctx, bumpBatchProduct); err != nil {
			return err
		}
		changed := make([]*catalog.Product, 0, len(products))
		for _, product := range products {
			snapshot := intakeScaleEvent(0, 3, "x").Snapshot
			snapshot.ProductID = product.State().ProductID
			snapshot.TenantID = product.State().TenantID
			if _, err := product.Apply(snapshot, time.Now()); err != nil {
				return err
			}
			changed = append(changed, product)
		}
		return tx.Products().SaveMany(ctx, changed)
	})
	if !errors.Is(err, catalog.ErrConflict) {
		t.Fatal("конфликт версии одного товара должен откатить пачку", err)
	}
	assertBatchProducts(t, pool, [5]int64{batchProductCount, 2, 2, 2, 12})
}

func TestProjectionKeepsNullAndZeroSignals(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	uow := postgres.NewUnitOfWork(pool)
	projector := seedProjectionIntake(ctx, t, uow, pool, 0)
	event := appcatalog.StockEvent{
		TenantID:  "t0",
		ProductID: "null-signals",
		Stock:     catalog.StockSignal{Revision: 2, At: at(2), Available: 0},
	}
	if err := projector.ApplyStock(ctx, event); err != nil {
		t.Fatal(err)
	}
	withoutPrice := readProjectionSignals(t, uow, event)
	if !withoutPrice.HasStock || withoutPrice.Available != 0 || withoutPrice.HasPrice ||
		withoutPrice.SalesCount != nil || !withoutPrice.StockAt.Equal(at(2)) || !withoutPrice.PriceAt.IsZero() {
		t.Fatalf("пустая цена и нулевой остаток: %+v", withoutPrice)
	}
	event.Price = &catalog.PriceSignal{Price: money.FromKopecks(0), At: at(3)}
	if err := projector.ApplyStock(ctx, event); err != nil {
		t.Fatal(err)
	}
	want := readProjectionSignals(t, uow, event)
	if !want.HasPrice || want.Price.Kopecks() != 0 || !want.PriceAt.Equal(at(3)) ||
		want.Version != withoutPrice.Version+1 {
		t.Fatalf("нулевая цена и время её публикации: %+v", want)
	}
	if err := projector.ApplyStock(ctx, event); err != nil {
		t.Fatal(err)
	}
	event.Stock = catalog.StockSignal{Revision: 1, At: at(4), Available: 9}
	event.Price = &catalog.PriceSignal{Price: money.FromKopecks(100), At: at(1)}
	if err := projector.ApplyStock(ctx, event); err != nil {
		t.Fatal(err)
	}
	got := readProjectionSignals(t, uow, event)
	if got.Version != want.Version || !got.UpdatedAt.Equal(want.UpdatedAt) ||
		got.Available != 0 || got.StockRevision != 2 || !got.StockAt.Equal(at(2)) ||
		got.Price.Kopecks() != 0 || !got.PriceAt.Equal(at(3)) {
		t.Fatalf("старый или повторный сигнал изменил запись: %+v", got)
	}
}

func readProjectionSignals(t *testing.T, uow *postgres.UnitOfWork, event appcatalog.StockEvent) catalog.SignalsState {
	t.Helper()
	var state catalog.SignalsState
	err := uow.Do(context.Background(), func(ctx context.Context, tx ports.Tx) error {
		signals, err := tx.Signals().Get(ctx, event.TenantID, event.ProductID)
		if err == nil {
			state = signals.State()
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func batchKeys() []ids.OfferID {
	keys := make([]ids.OfferID, 0, batchProductCount)
	for n := range batchProductCount {
		snapshot := intakeScaleEvent(n, 1, "x").Snapshot
		keys = append(keys, ids.OfferID{Tenant: snapshot.TenantID, Product: snapshot.ProductID})
	}
	return keys
}

// assertBatchProducts сверяет число товаров пачки, границы ревизий и версий.
func assertBatchProducts(t *testing.T, pool *pgxpool.Pool, want [5]int64) {
	t.Helper()
	var got [5]int64
	row := pool.QueryRow(context.Background(), batchProductsState)
	if err := row.Scan(&got[0], &got[1], &got[2], &got[3], &got[4]); err != nil || got != want {
		t.Fatal("товары пачки", got, want)
	}
}

// Вердикты с пустым списком причин пишутся пачкой без отката: та же запись строки, что и
// одиночное сохранение. Отсутствующие причины (nil) домен в сохраняемом вердикте не порождает
// (Evaluate и Decide всегда задают список); их запись как jsonb null, а не SQL NULL, проверяет
// TestVerdictWriteKeepsNullJSON на строке записи.
func TestVerdictBatchKeepsEmptyReasons(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	uow := postgres.NewUnitOfWork(pool)
	err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		verdicts := []*moderation.Verdict{moderation.NewVerdict("t2", "v2"), moderation.NewVerdict("t1", "v1")}
		for _, verdict := range verdicts {
			// Пустые правила допускают товар с пустым списком причин.
			verdict.Evaluate(1, 1, moderation.Rules{}, moderation.Input{}, at(0))
		}
		return tx.ModerationVerdicts().SaveMany(ctx, verdicts)
	})
	if err != nil {
		t.Fatal(err)
	}
	var count, empty int
	query := `SELECT count(*), count(*) FILTER (WHERE reasons = '[]'::jsonb) FROM moderation_verdicts`
	if err := pool.QueryRow(ctx, query).Scan(&count, &empty); err != nil || count != 2 || empty != 2 {
		t.Fatal("вердикты без причин", count, empty, err)
	}
}
