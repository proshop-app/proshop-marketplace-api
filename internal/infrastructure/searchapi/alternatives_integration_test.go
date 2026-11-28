//go:build integration

package searchapi_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/pgtest"
	transport "github.com/proshop-app/proshop-marketplace/internal/interfaces/http"
)

const (
	alternativesModel   = "clothes:brand:shirt"
	alternativesTenants = `INSERT INTO tenants (tenant_id, slug, status, version, event_at, updated_at)
        SELECT id, id, 'active', 1, now(), now() FROM unnest(ARRAY['alt-one','alt-two','alt-hidden']) id`
	alternativesParticipants = `INSERT INTO participants (
        tenant_id, slug, name, stage, enabled, delivery_valid, version, created_at, updated_at
    )
        SELECT tenant_id, slug, slug, 'connected', true, tenant_id <> 'alt-hidden', 1, now(), now() FROM tenants`
	alternativesProducts = `INSERT INTO catalog_products (
        tenant_id, product_id, revision, deleted, card, price, base_price, available, projected_at, version, updated_at
    ) SELECT tenant_id, product_id, 1, false,
        jsonb_build_object('modelKey', $1::text, 'visible', visible, 'publication', '{"published":true}'::jsonb),
        12345, 15000, 2, now(), 1, now()
    FROM (VALUES ('alt-one','red',true), ('alt-two','blue',true), ('alt-two','green',true),
        ('alt-two','hidden',false), ('alt-hidden','white',true)) AS fixture(tenant_id,product_id,visible)`
	alternativesVerdicts = `INSERT INTO moderation_verdicts (
        tenant_id, product_id, revision, rules_revision, taxonomy_version, status, reasons,
        decided_by, version, updated_at
    ) SELECT tenant_id, product_id, 1, 1, 1, 'allowed', '[]'::jsonb, 'rule', 1, now() FROM catalog_products`
)

type alternativesTestResponse struct {
	Shops []struct {
		TenantID string      `json:"tenantId"`
		MinPrice json.Number `json:"minPrice"`
		Seller   struct {
			Slug string `json:"slug"`
		} `json:"seller"`
		Offers []struct {
			ID    string `json:"id"`
			Image string `json:"image"`
			Axes  []struct {
				Code  string `json:"code"`
				Value string `json:"value"`
			} `json:"axes"`
		} `json:"offers"`
	} `json:"shops"`
	Total     int  `json:"total"`
	Truncated bool `json:"truncated"`
}

func TestAlternativesHTTPThroughPostgresAndOpenSearch(t *testing.T) {
	address := os.Getenv("TEST_ALTERNATIVES_SEARCH_API_URL")
	if address == "" {
		t.Skip("TEST_ALTERNATIVES_SEARCH_API_URL должен указывать на отдельный процесс marketplace-fixture")
	}
	if address == os.Getenv("TEST_SEARCH_API_URL") || address == os.Getenv("TEST_INDEX_RECOVERY_SEARCH_API_URL") {
		t.Fatal("тест альтернатив требует собственного поколения")
	}
	index := testSearchIndexAt(t, address)
	pool := pgtest.Pool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, alternativesTenants+"; "+alternativesParticipants); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, alternativesProducts, alternativesModel); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, alternativesVerdicts); err != nil {
		t.Fatal(err)
	}
	seedAlternativesIndex(ctx, t, index)

	readPool := postgres.Single(pool)
	handler := transport.NewHandler(transport.Deps{
		Catalog:                appcatalog.NewQueries(nil, index, nil, nil, nil, nil),
		Alternatives:           appcatalog.NewAlternativeQueries(index, postgres.NewOfferAlternatives(readPool)),
		SellersCounts:          postgres.NewSellersCounts(readPool),
		Logger:                 slog.Default(),
		Registerer:             prometheus.NewRegistry(),
		RequestTimeout:         5 * time.Second,
		ReferenceImportTimeout: time.Second,
	})
	const path = "/api/v1/catalog/offers/alt-one~red"
	cardResponse := getCatalogOffer(handler, path)
	var card struct {
		ID           string `json:"id"`
		SellersCount int    `json:"sellersCount"`
	}
	if cardResponse.Code != http.StatusOK {
		t.Fatalf("карточка: HTTP %d: %s", cardResponse.Code, cardResponse.Body.String())
	}
	if err := json.NewDecoder(cardResponse.Body).Decode(&card); err != nil {
		t.Fatal(err)
	}
	if card.ID != "alt-one~red" || card.SellersCount != 2 {
		t.Fatalf("карточка: %+v", card)
	}
	checkAlternativesHTTP(t, getCatalogOffer(handler, path+"/alternatives"), card.SellersCount-1)
}

func getCatalogOffer(handler http.Handler, path string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, path, nil)
	request.Header.Set("X-Marketplace-Money-Unit", "RUB")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func checkAlternativesHTTP(t *testing.T, response *httptest.ResponseRecorder, otherShops int) {
	t.Helper()
	var body alternativesTestResponse
	if response.Code != http.StatusOK || response.Header().Get("X-Marketplace-Money-Unit") != "RUB" {
		t.Fatalf("HTTP %d: %s", response.Code, response.Body.String())
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Truncated || body.Total != otherShops || len(body.Shops) != 1 {
		t.Fatalf("магазины: %+v", body)
	}
	shop := body.Shops[0]
	if shop.TenantID != "alt-two" || shop.Seller.Slug != "alt-two" ||
		shop.MinPrice.String() != "123.45" || len(shop.Offers) != 2 {
		t.Fatalf("магазин: %+v", shop)
	}
	for i, color := range []string{"blue", "green"} {
		offer := shop.Offers[i]
		if offer.ID != "alt-two~"+color || offer.Image != color+".jpg" || len(offer.Axes) != 1 ||
			offer.Axes[0].Code != "color" || offer.Axes[0].Value != color {
			t.Fatalf("вариант %s: %+v", color, offer)
		}
	}
}

func seedAlternativesIndex(ctx context.Context, t *testing.T, index ports.OfferIndex) {
	t.Helper()
	generation, err := index.NewGeneration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	other := singleOfferTile(alternativesColor("alt-two", "blue"))
	// Скрытые в PostgreSQL предложения пока ещё присутствуют в индексе.
	for position, color := range []string{"green", "hidden"} {
		member := alternativesColor("alt-two", color)
		member.TileKey = other.Tile.Key
		member.Variants.Position = position + 1
		other.Tile.Members = append(other.Tile.Members, member)
	}
	docs := []ports.OfferDocument{
		singleOfferTile(alternativesColor("alt-one", "red")),
		other,
		singleOfferTile(alternativesColor("alt-hidden", "white")),
	}
	if err := index.PutGeneration(ctx, generation, docs); err != nil {
		t.Fatal(err)
	}
	if err := index.Activate(ctx, generation); err != nil {
		t.Fatal(err)
	}
}

func alternativesColor(tenant, color string) ports.OfferDocument {
	return ports.OfferDocument{
		ID:             tenant + "~" + color,
		TenantID:       tenant,
		ProductID:      color,
		SellerSlug:     tenant,
		SellerName:     tenant,
		Name:           "Рубашка",
		CategoryID:     "shirts",
		CategoryPath:   []string{"shirts"},
		ModelKey:       alternativesModel,
		ModelKeySource: "identity",
		VariantsID:     "shirt",
		Variants: &catalog.Variants{
			GroupID: "shirt",
			Axes: []catalog.VariantAxis{
				{
					Key:   "platform.color",
					Code:  "color",
					Name:  "Цвет",
					Value: color,
				},
			},
		},
		Image:     color + ".jpg",
		Price:     12345,
		BasePrice: 15000,
		Available: 2,
		InStock:   true,
		Visible:   true,
		Listed:    true,
		Version:   1,
		UpdatedAt: time.Unix(100, 0).UTC(),
	}
}
