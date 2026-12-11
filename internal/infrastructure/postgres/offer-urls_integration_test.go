//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	apphttp "github.com/proshop-app/proshop-marketplace/internal/interfaces/http"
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
	testShopOfferPath    = "/api/v1/shops/t1/offers/"
	testOfferIDPath      = "/api/v1/catalog/offers/t1~p1"
)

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

func TestOfferByURL(t *testing.T) {
	pool := testPool(t)
	uow := postgres.NewUnitOfWork(pool)
	seedMigrationParticipant(t, pool, uow, "t1")

	index := fake.NewIndex()
	reads := 0
	index.BeforeGet = func(_ context.Context, _ string) error {
		reads++
		return nil
	}
	urls := postgres.NewOfferURLs(postgres.Single(pool))
	queries := appcatalog.NewQueries(uow, index, nil, nil, nil, nil, urls)
	handler := apphttp.NewHandler(apphttp.Deps{
		Catalog:                queries,
		Logger:                 slog.Default(),
		Registerer:             prometheus.NewRegistry(),
		RequestTimeout:         time.Second,
		ReferenceImportTimeout: time.Second,
	})

	initial := saveOfferURL(t, uow, "p1", "pervaya", 1)
	saveOfferURL(t, uow, "p1", "PERVAYA", 2)
	assertOfferURLHistoryCount(t, pool, 0)
	current := saveOfferURL(t, uow, "p1", "", 3)
	if initial != "pervaya" || current != "yozh---sumka" {
		t.Fatal(initial, current)
	}
	second := saveOfferURL(t, uow, "p2", "", 1)
	if second != "yozh---sumka-sku1" {
		t.Fatal(second)
	}
	assertOfferURLHistoryCount(t, pool, 1)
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
	if reads != 3 {
		t.Fatal("на каждую успешную карточку нужен один запрос к поиску", reads)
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
	if reads != 3 {
		t.Fatal("промах по адресу и ошибка параметров не читают поиск", reads)
	}

	reused := saveOfferURL(t, uow, "p2", "pervaya", 2)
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

func saveOfferURL(t *testing.T, uow *postgres.UnitOfWork, id ids.ProductID, url string, revision int64) string {
	t.Helper()
	ctx := context.Background()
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
