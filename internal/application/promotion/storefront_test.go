package promotion_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/testutil/catalogfixture"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	app "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

func TestSponsoredPrepareQueryAndPrices(t *testing.T) {
	e := setup()
	ctx := context.Background()
	c := e.create(t, "category_slot")
	c.Status = promotion.Active
	e.store.SeedPromotion(c)
	e.clock.Advance(72 * time.Hour)
	query := ports.OfferQuery{
		CategoryID: "c1",
	}
	rows, err := e.service.Sponsored(ctx, query)
	if err != nil || len(rows) != 1 || rows[0].Offer.Price != 100 {
		t.Fatal(rows, err)
	}
	e.store.SeedTaxonomy(taxonomy.Definition{
		Attributes: []taxonomy.Attribute{{Code: "a1", Type: "enum", Facet: true}},
		Version:    1,
		Categories: []taxonomy.Category{{ID: "c1", Schema: "s1"}},
		Schemas:    map[string]taxonomy.Schema{"s1": {}},
	})
	service := app.NewService(e.store, e.clock, &fake.IDs{}, e.index, app.Config{
		Location:    time.UTC,
		SearchDepth: 100,
		Random:      fake.Random{},
		Catalog:     catalogfixture.NewCatalogQueries(e.store, e.index, nil, nil, nil, fake.NewClock(time.Time{})),
	})
	if _, err := service.Sponsored(ctx, ports.OfferQuery{Text: "Товар", TrackQuery: true}); err != nil {
		t.Fatal(err)
	}
	if e.index.Query.Text != "" {
		t.Fatalf("без размещений поиска движок не нужен: %+v", e.index.Query)
	}
	search := c
	search.ID = "ffffffff-ffff-ffff-ffff-ffffffffffff"
	search.PlacementCode = "search_slot"
	e.store.SeedPromotion(search)
	if _, err := service.Sponsored(ctx, ports.OfferQuery{Text: "Товар", TrackQuery: true}); err != nil {
		t.Fatal(err)
	}
	if e.index.Query.TrackQuery || e.index.Query.Text != "Товар" {
		t.Fatalf("рекламный поиск после PrepareQuery: %+v", e.index.Query)
	}
	if e.index.Query.Facets == nil || len(*e.index.Query.Facets) != 0 || len(e.index.Query.FacetFields) != 0 {
		t.Fatalf("рекламный подбор запросил ненужные фасеты: %+v", e.index.Query)
	}

	if _, err := service.Sponsored(ctx, ports.OfferQuery{CategoryID: "unknown"}); err == nil {
		t.Fatal("PrepareQuery должен отклонить неизвестную категорию")
	}
	rows, err = service.Sponsored(ctx, ports.OfferQuery{CategoryID: "c1"})
	if err != nil || len(rows) != 1 || rows[0].Offer.Price != 100 {
		t.Fatal(rows, err)
	}
}

func TestSponsoredRespectsBuyerFilters(t *testing.T) {
	e := setup()
	c := e.create(t, "category_slot")
	c.Status = promotion.Active
	e.store.SeedPromotion(c)
	e.clock.Advance(72 * time.Hour)
	low, price, high := int64(50), int64(100), int64(150)
	brand := func(value string) map[string]ports.AttributeFilter {
		return map[string]ports.AttributeFilter{"brand": {Values: []string{value}}}
	}
	for name, test := range map[string]struct {
		query ports.OfferQuery
		rows  int
	}{
		"без фильтров":     {rows: 1},
		"цена внутри":      {query: ports.OfferQuery{PriceMin: &price, PriceMax: &price}, rows: 1},
		"дороже предела":   {query: ports.OfferQuery{PriceMax: &low}},
		"дешевле предела":  {query: ports.OfferQuery{PriceMin: &high}},
		"свой магазин":     {query: ports.OfferQuery{TenantIDs: []string{"t1"}}, rows: 1},
		"чужой магазин":    {query: ports.OfferQuery{TenantIDs: []string{"t2"}}},
		"в наличии":        {query: ports.OfferQuery{InStock: true, InStockSet: true}, rows: 1},
		"нет в наличии":    {query: ports.OfferQuery{InStockSet: true}},
		"выбранный бренд":  {query: ports.OfferQuery{Attributes: brand("b1")}, rows: 1},
		"остальные бренды": {query: ports.OfferQuery{Attributes: brand("b2")}},
	} {
		t.Run(name, func(t *testing.T) {
			test.query.CategoryID = "c1"
			rows, err := e.service.Sponsored(context.Background(), test.query)
			if err != nil || len(rows) != test.rows {
				t.Fatal(rows, err)
			}
		})
	}
}

func TestSponsoredSkipsSoldOut(t *testing.T) {
	e := setup()
	c := e.create(t, "category_slot")
	c.Status = promotion.Active
	e.store.SeedPromotion(c)
	e.clock.Advance(72 * time.Hour)
	e.store.SeedProduct(promotedProduct("p1", 0))
	rows, err := e.service.Sponsored(context.Background(), ports.OfferQuery{CategoryID: "c1"})
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}

func TestSameProductTakesOnePosition(t *testing.T) {
	e := setup()
	ctx := context.Background()
	e.decide(t, e.create(t, "category_slot"), promotion.Submit)
	second := e.create(t, "category_slot")
	second.Position = 5
	e.store.SeedPromotion(second)
	submit := app.Command{Action: promotion.Submit, ExpectedVersion: second.Version}
	_, err := e.service.Decide(ctx, app.Access{TenantID: "t1"}, second.ID, submit)
	if !errors.Is(err, promotion.ErrAlreadyPromoted) {
		t.Fatal(err)
	}
	second.Target.OfferID.Product = "p2"
	e.store.SeedPromotion(second)
	if _, err := e.service.Decide(ctx, app.Access{TenantID: "t1"}, second.ID, submit); err != nil {
		t.Fatal(err)
	}
}
