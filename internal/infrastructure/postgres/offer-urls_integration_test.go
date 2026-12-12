//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	httpbuyer "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/buyer"
	httpcatalog "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog"
	httpkit "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	httppromotion "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/promotion"
	httptaxonomy "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/taxonomy"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	kafkago "github.com/segmentio/kafka-go"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/messaging"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	apphttp "github.com/proshop-app/proshop-marketplace/internal/interfaces/http"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/kafka"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	offerURLSeed = `
        INSERT INTO catalog_products (tenant_id, product_id, revision, version, deleted, card, price, base_price,
            projected_at, store_ranked_at, store_ranked_revision, updated_at)
        SELECT $1, product, 1, 1, false, jsonb_build_object('name', $2::text, 'url', url), 100, 100,
            now(), now(), 1, now()
        FROM unnest($3::text[], $4::text[]) AS seed(product, url)`
	offerURLRows = `
        SELECT product_id, card->>'url' FROM catalog_products WHERE tenant_id = $1 ORDER BY product_id`
	offerURLHistoryCount = `SELECT count(*) FROM catalog_offer_url_history WHERE tenant_id = $1`
	offerURLRaceSnapshot = `{
        "version": 1, "tenantId": "t1", "productId": "p2", "revision": 1, "operation": "upsert",
        "product": {"id": "p2", "name": "Товар", "sku": "ABC"}
    }`
	offerURLParkedCount = `SELECT count(*) FROM parked_events`
	testShopOfferPath   = "/api/v1/shops/t1/offers/"
	testOfferIDPath     = "/api/v1/catalog/offers/t1~p1"
)

type offerURLHistoryTrace struct {
	queries int
}

func (trace *offerURLHistoryTrace) TraceQueryStart(
	ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData,
) context.Context {
	trace.queries++
	return ctx
}

func (*offerURLHistoryTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestOfferURLHistoryReadsEveryMiss(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	cfg := pool.Config()
	trace := &offerURLHistoryTrace{}
	cfg.ConnConfig.Tracer = trace
	readPool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer readPool.Close()

	uow := postgres.NewUnitOfWork(pool)
	seedMigrationParticipant(t, pool, uow, "t1")
	saveOfferURL(ctx, t, uow, "p1", "old", 1)

	history := postgres.NewOfferURLs(core.Single(readPool))
	for want := 1; want <= 2; want++ {
		if _, err := history.ByURL(ctx, "t1", "old"); !errors.Is(err, catalog.ErrOfferNotFound) {
			t.Fatal(err)
		}
		if trace.queries != want {
			t.Fatalf("SQL-запросов: %d, ожидалось %d", trace.queries, want)
		}
	}
	saveOfferURL(ctx, t, uow, "p1", "new", 2)
	id, err := history.ByURL(ctx, "t1", "old")
	if err != nil || id != (ids.OfferID{Tenant: "t1", Product: "p1"}) || trace.queries != 3 {
		t.Fatal(id, err, trace.queries)
	}
}

func TestOfferURLMigration(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	if err := postgres.MigrateDownTo(ctx, pool, 97); err != nil {
		t.Fatal(err)
	}

	uow := postgres.NewUnitOfWork(pool)
	seedMigrationParticipant(t, pool, uow, "t1")
	seedMigrationParticipant(t, pool, uow, "t2")
	keys := []string{"p1", "p2", "p3", "p4", "p5"}
	supplied := []string{"", "YOZH---SUMKA", "yozh---sumka", "", "zanyato-mp-1"}
	if _, err := pool.Exec(ctx, offerURLSeed, "t1", "Ёж _ сумка!", keys, supplied); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, offerURLSeed, "t2", "Ёж _ сумка!", keys[:1], supplied[:1]); err != nil {
		t.Fatal(err)
	}
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	assertOfferURLs(t, pool, "t1", map[string]string{
		"p1": "yozh---sumka-mp-2",
		"p2": "yozh---sumka",
		"p3": "yozh---sumka-mp-3",
		"p4": "yozh---sumka-mp-4",
		"p5": "zanyato-mp-1",
	})
	assertOfferURLs(t, pool, "t2", map[string]string{"p1": "yozh---sumka"})
	assertOfferURLHistoryCount(t, pool, 0)
}

func TestOfferURLConcurrentBatches(t *testing.T) {
	t.Run("same-then-other", func(t *testing.T) {
		testOfferURLConcurrentBatches(t, "same", "other")
	})
	t.Run("other-then-same", func(t *testing.T) {
		testOfferURLConcurrentBatches(t, "other", "same")
	})
}

func testOfferURLConcurrentBatches(t *testing.T, first, second string) {
	t.Helper()
	pool := testPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	uow := postgres.NewUnitOfWork(pool)
	seedMigrationParticipant(t, pool, uow, "t1")
	seedMigrationParticipant(t, pool, uow, "t2")
	saveOfferURL(ctx, t, uow, "p5", "stable", 1)

	winner, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = winner.Rollback(ctx) }()
	if _, err := winner.Exec(ctx, offerURLSeed, "t1", "Товар", []string{"p1"}, []string{first}); err != nil {
		t.Fatal(err)
	}

	// Вторая пачка сначала занимает второй адрес, затем претендует на первый.
	// Первая транзакция сможет занять второй адрес сразу после отказа второй пачки.
	products, urls := []string{"p3", "p4"}, []string{second, first}
	started := time.Now()
	_, err = pool.Exec(ctx, offerURLSeed, "t1", "Товар", products, urls)
	var contention *pgconn.PgError
	if !errors.As(err, &contention) || contention.Code != "40001" {
		t.Fatal("конкурирующая пачка должна сразу получить конфликт адреса:", err)
	}
	t.Logf("встречная пачка: SQLSTATE %s за %s до COMMIT", contention.Code, time.Since(started))

	if _, err := pool.Exec(ctx, offerURLSeed, "t2", "Товар", []string{"p1"}, []string{"same"}); err != nil {
		t.Fatal("пачка другого магазина:", err)
	}
	for revision, supplied := range []string{"stable", "STABLE"} {
		if url := saveOfferURL(ctx, t, uow, "p5", supplied, int64(revision)+2); url != "stable" {
			t.Fatal("обновление карточки без смены адреса:", url)
		}
	}
	if _, err := winner.Exec(ctx, offerURLSeed, "t1", "Товар", []string{"p2"}, []string{second}); err != nil {
		t.Fatal("встречная вставка:", err)
	}
	if err := winner.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, offerURLSeed, "t1", "Товар", products, urls); err != nil {
		t.Fatal("повтор встречной пачки:", err)
	}
	assertOfferURLs(t, pool, "t1", map[string]string{
		"p1": first,
		"p2": second,
		"p3": second + "-7bc3ca68769437ce986455407dab2a1f",
		"p4": first + "-13207e3d5722030f6c97d69b4904d39d",
		"p5": "stable",
	})
	assertOfferURLs(t, pool, "t2", map[string]string{"p1": "same"})
}

func TestOfferURLSameNameRetriesThroughIntake(t *testing.T) {
	pool := testPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	uow := postgres.NewUnitOfWork(pool)
	clock := fake.NewClock(at(12))
	seedSummarySeller(t, uow, clock)
	winner, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = winner.Rollback(context.Background()) }()
	if _, err := winner.Exec(ctx, offerURLSeed, "t1", "Товар", []string{"p1"}, []string{""}); err != nil {
		t.Fatal(err)
	}

	projector := appcatalog.NewProjector(uow, clock, nil, "https://bucket.example")
	retries := 0
	consumer := kafka.NewConsumer(
		nil,
		kafka.NewRouter(projector, nil),
		messaging.NewParker(uow),
		kafka.ConsumerConfig{
			TopicPrefix: "test",
			MaxAttempts: 1,
			Ready:       pool.Ping,
			Now:         clock.Now,
			Backoff: func(int) time.Duration {
				retries++
				if err := winner.Commit(ctx); err != nil {
					t.Fatal(err)
				}
				return 0
			},
		},
		slog.Default(),
		kafka.NewConsumerMetrics(prometheus.NewRegistry()),
	)
	if err := consumer.Process(ctx, kafkago.Message{
		Topic: "test." + kafka.TopicProductProjected,
		Key:   []byte(`["t1","p2"]`),
		Value: []byte(offerURLRaceSnapshot),
		Time:  clock.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	var parked int
	if err := pool.QueryRow(ctx, offerURLParkedCount).Scan(&parked); err != nil || parked != 0 || retries != 1 {
		t.Fatal("ожидался один повтор без парковки:", retries, parked, err)
	}
	assertOfferURLs(t, pool, "t1", map[string]string{"p1": "tovar", "p2": "tovar-abc"})
}

func TestOfferByURL(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	uow := postgres.NewUnitOfWork(pool)
	seedMigrationParticipant(t, pool, uow, "t1")

	index := fake.NewIndex()
	urls := postgres.NewOfferURLs(core.Single(pool))
	queries := appcatalog.NewQueries(uow, index, nil, nil, nil, nil, urls)
	handler := apphttp.NewHandler(apphttp.Deps{
		Buyer: httpbuyer.Dependencies{
			Presentation: queries,
		},
		Catalog: httpcatalog.Dependencies{
			Queries: queries,
		},
		Promotion: httppromotion.Dependencies{
			Presentation: queries,
		},
		Taxonomy: httptaxonomy.Dependencies{
			Catalog: queries,
		},
		Logger:     slog.Default(),
		Registerer: prometheus.NewRegistry(),
		Budget: httpkit.Budget{
			RequestTimeout:         time.Second,
			ReferenceImportTimeout: time.Second,
		},
	})

	initial := saveOfferURL(ctx, t, uow, "p1", "pervaya", 1)
	saveOfferURL(ctx, t, uow, "p1", "PERVAYA", 2)
	assertOfferURLHistoryCount(t, pool, 0)
	current := saveOfferURL(ctx, t, uow, "p1", "", 3)
	if initial != "pervaya" || current != "yozh---sumka" {
		t.Fatal(initial, current)
	}
	second := saveOfferURL(ctx, t, uow, "p2", "", 1)
	if second != "yozh---sumka-sku1" {
		t.Fatal(second)
	}
	assertOfferURLHistoryCount(t, pool, 1)

	// История разрешает прежний адрес даже при отставании индексирования.
	publishURLOffer(t, index, "p1", "indexed", true)
	previous := offerURLRequest(handler, testShopOfferPath+initial, true)
	assertOfferURLResponse(t, previous, http.StatusOK, "indexed")
	pending := offerURLRequest(handler, testShopOfferPath+current, true)
	assertOfferURLResponse(t, pending, http.StatusNotFound, "catalog.offer_not_found")

	publishURLOffer(t, index, "p1", current, true)

	byID := offerURLRequest(handler, testOfferIDPath+"?deliveryCarrier=cdek&deliveryRegion=RU-MOW", true)
	assertOfferURLResponse(t, byID, http.StatusOK, current)
	for _, url := range []string{"PERVAYA", "YOZH---SUMKA"} {
		byURL := offerURLRequest(handler, testShopOfferPath+url+"?deliveryCarrier=cdek&deliveryRegion=RU-MOW", true)
		assertOfferURLResponse(t, byURL, http.StatusOK, current)
		if byURL.Body.String() != byID.Body.String() {
			t.Fatal(byURL.Body.String(), byID.Body.String())
		}
		for _, key := range []string{"Cache-Control", "Content-Type", "Vary", "X-Marketplace-Money-Unit"} {
			if byURL.Header().Get(key) != byID.Header().Get(key) {
				t.Fatal(key, byURL.Header(), byID.Header())
			}
		}
	}

	for _, url := range []string{"missing", "/api/v1/shops/t2/offers/pervaya"} {
		path := url
		if !strings.HasPrefix(path, "/") {
			path = testShopOfferPath + path
		}
		assertOfferURLResponse(t, offerURLRequest(handler, path, true), http.StatusNotFound, "catalog.offer_not_found")
	}
	for _, path := range []string{
		testShopOfferPath,
		strings.TrimSuffix(testShopOfferPath, "/"),
		testShopOfferPath + strings.Repeat("a", 201),
	} {
		assertOfferURLResponse(t, offerURLRequest(handler, path, true), http.StatusBadRequest, "catalog.invalid_query")
	}
	withoutMoneyUnit := offerURLRequest(handler, testShopOfferPath+current, false)
	assertOfferURLResponse(t, withoutMoneyUnit, http.StatusConflict, "api.money_unit_required")

	reused := saveOfferURL(ctx, t, uow, "p2", "pervaya", 2)
	publishURLOffer(t, index, "p2", reused, true)
	response := offerURLRequest(handler, testShopOfferPath+"pervaya", true)
	assertOfferURLResponse(t, response, http.StatusOK, "pervaya")
	if !strings.Contains(response.Body.String(), `"id":"t1~p2"`) {
		t.Fatal(response.Body.String())
	}

	// Скрытый текущий товар не освобождает адрес в пользу прежнего владельца.
	publishURLOffer(t, index, "p2", reused, false)
	hidden := offerURLRequest(handler, testShopOfferPath+"pervaya", true)
	assertOfferURLResponse(t, hidden, http.StatusNotFound, "catalog.offer_not_found")
	hiddenByID := offerURLRequest(handler, "/api/v1/catalog/offers/t1~p2", true)
	assertOfferURLResponse(t, hiddenByID, http.StatusNotFound, "catalog.offer_not_found")
	if hiddenByID.Header().Get("Cache-Control") != hidden.Header().Get("Cache-Control") {
		t.Fatal(hiddenByID.Header(), hidden.Header())
	}
}

func assertOfferURLs(t *testing.T, pool *pgxpool.Pool, tenant string, want map[string]string) {
	t.Helper()
	rows, err := pool.Query(context.Background(), offerURLRows, tenant)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var product, url string
		if err := rows.Scan(&product, &url); err != nil || url != want[product] {
			t.Fatal(product, url, want, err)
		}
		count++
	}
	if count != len(want) || rows.Err() != nil {
		t.Fatal(count, want, rows.Err())
	}
}

func assertOfferURLHistoryCount(t *testing.T, pool *pgxpool.Pool, want int) {
	t.Helper()
	var count int
	row := pool.QueryRow(context.Background(), offerURLHistoryCount, "t1")
	if err := row.Scan(&count); err != nil || count != want {
		t.Fatal(count, want, err)
	}
}

func saveOfferURL(
	ctx context.Context, t *testing.T, uow *postgres.UnitOfWork, id ids.ProductID, url string, revision int64,
) string {
	t.Helper()
	snapshot := catalog.Snapshot{
		TenantID:  "t1",
		ProductID: id,
		Revision:  revision,
		At:        at(int(revision)),
		Card: catalog.Card{
			Name: "Ёж _ сумка!",
			SKU:  "SKU1",
			URL:  url,
		},
	}
	var product *catalog.Product
	if err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		var err error
		if revision == 1 {
			product, err = catalog.NewProduct(snapshot, snapshot.At)
		} else {
			product, err = tx.Products().Get(ctx, snapshot.TenantID, id)
			if err == nil {
				_, err = product.Apply(snapshot, snapshot.At)
			}
		}
		if err != nil {
			return err
		}
		return tx.Products().Save(ctx, product)
	}); err != nil {
		t.Fatal(err)
	}
	return product.State().Card.URL
}

func publishURLOffer(t *testing.T, index *fake.Index, id, url string, visible bool) {
	t.Helper()
	if err := index.Put(context.Background(), []ports.OfferDocument{
		{
			ID:          "t1~" + id,
			TenantID:    "t1",
			SellerSlug:  "t1",
			ProductID:   id,
			Name:        "Товар",
			Description: "Описание товара",
			Assets:      []string{"image.jpg"},
			VariantsID:  "g1",
			Visible:     visible,
			URL:         url,
		},
	}); err != nil {
		t.Fatal(err)
	}
}

func offerURLRequest(handler http.Handler, path string, rubles bool) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, path, nil)
	if rubles {
		request.Header.Set("X-Marketplace-Money-Unit", "RUB")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func assertOfferURLResponse(t *testing.T, response *httptest.ResponseRecorder, status int, value string) {
	t.Helper()
	if response.Code != status {
		t.Fatal(status, response.Code, response.Body.String())
	}
	if status == http.StatusOK {
		if !strings.Contains(response.Body.String(), fmt.Sprintf(`"url":%q`, value)) {
			t.Fatal(response.Body.String())
		}
		return
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Error.Code != value {
		t.Fatal(value, response.Body.String(), err)
	}
}
