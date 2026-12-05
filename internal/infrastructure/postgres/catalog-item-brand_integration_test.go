//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/random"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/referencecatalog"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func TestCatalogItemProjectionOnlyIncludesConfirmedBrand(t *testing.T) {
	ctx := context.Background()
	f := newItemTestFixture(t)
	service := appreference.NewService(f.uow, fake.NewClock(at(0)), random.IDs{}, nil, appreference.Config{})
	for _, seed := range []struct {
		product ids.ProductID
		name    string
		model   string
		status  reference.Status
	}{
		{product: "p1", name: "Кандидат", model: "A1", status: reference.StatusCandidate},
		{product: "p2", name: "Канон", model: "A2", status: reference.StatusConfirmed},
	} {
		if _, err := service.Create(ctx, appreference.CreateCommand{
			Dictionary: reference.BrandDictionary,
			Name:       seed.name,
			Status:     seed.status,
		}); err != nil {
			t.Fatal(err)
		}
		f.apply(t, itemTestEvent("shop-a", seed.product, seed.name, seed.model, 0, 1))
	}
	projection := postgres.NewItemProjection(postgres.Single(f.pool), itemTestImageOrigin)
	docs, err := projection.ItemPage(ctx, 0, 10)
	if err != nil || len(docs) != 2 {
		t.Fatal(docs, err)
	}
	if docs[0].Item.Brand != nil || docs[1].Item.Brand == nil || docs[1].Item.Brand.ID == nil ||
		docs[1].Item.Brand.Name != "Канон" {
		t.Fatalf("бренды в индексе товаров: %+v, %+v", docs[0].Item.Brand, docs[1].Item.Brand)
	}
	f.tx(t, func(ctx context.Context, tx ports.Tx) error {
		keys, err := tx.Reference().ConfirmedKeys(ctx, reference.BrandDictionary, []string{"кандидат", "канон"})
		if err == nil && (len(keys) != 1 || !keys["канон"]) {
			t.Errorf("подтверждённые написания: %v", keys)
		}
		return err
	})
}

func TestCatalogItemCandidateBrandKeepsExactLinksAfterReview(t *testing.T) {
	ctx := context.Background()
	f := newItemTestFixture(t)
	service := appreference.NewService(f.uow, fake.NewClock(at(0)), random.IDs{}, nil, appreference.Config{})
	created, err := service.Create(ctx, appreference.CreateCommand{
		Dictionary: reference.BrandDictionary,
		Name:       "Марка",
		Status:     reference.StatusCandidate,
	})
	if err != nil {
		t.Fatal(err)
	}
	brandID := string(created.Entry.ID)
	resolver := referencecatalog.New(service)
	if id, found, err := resolver.ResolveDictionary(ctx, reference.BrandDictionary, "Марка"); err != nil ||
		!found || id != brandID {
		t.Fatal(id, found, err)
	}

	a := itemTestEvent("shop-a", "p1", "Марка", "A-12", 0, 1)
	b := itemTestEvent("shop-b", "p1", "марка", "A12", 0, 1)
	other := itemTestEvent("shop-c", "p1", "Другая марка", "A12", 0, 1)
	for _, event := range []appcatalog.ProductEvent{a, other} {
		event.Snapshot.Card.Marketplace.Attributes["gtin"] = json.RawMessage(`"4006381333931"`)
	}
	if err := f.projector.ApplyProducts(ctx, []appcatalog.ProductEvent{a, b, other}); err != nil {
		t.Fatal(err)
	}
	first, second, foreign := f.link(t, "shop-a", "p1"), f.link(t, "shop-b", "p1"), f.link(t, "shop-c", "p1")
	if first.source != catalog.ItemCreated || second.source != catalog.ItemMatched ||
		foreign.source != catalog.ItemCreated || first.item == 0 || first.item != second.item ||
		foreign.item == 0 || foreign.item == first.item {
		t.Fatal(first, second, foreign)
	}

	for _, tenant := range []ids.TenantID{"shop-a", "shop-b", "shop-c"} {
		testItemExec(t, f.pool, seedItemVerdict, tenant, "p1", at(1))
	}
	projection := postgres.NewItemProjection(postgres.Single(f.pool), itemTestImageOrigin)
	docs, err := projection.PendingItems(ctx, 10)
	if err != nil || len(docs) != 2 || docs[0].ItemID != strconv.FormatInt(first.item, 10) ||
		docs[0].Item.SellersCount != 2 || docs[0].Item.Brand != nil || docs[1].Item.Brand != nil {
		t.Fatal(docs, err)
	}
	if err := projection.ConfirmItems(ctx, docs); err != nil {
		t.Fatal(err)
	}
	assertItemLinksAfterBrandReview(t, f, service, created, first, second, projection)
}

func assertItemLinksAfterBrandReview(
	t *testing.T,
	f itemTestFixture,
	service *appreference.Service,
	created appreference.EntryResult,
	first, second itemTestLink,
	projection *postgres.ItemProjection,
) {
	t.Helper()
	ctx := context.Background()
	result, err := service.Review(ctx, appreference.ReviewCommand{
		Dictionary: reference.BrandDictionary,
		IfMatch:    created.Entry.Revision,
		Status:     reference.StatusConfirmed,
		Selection:  reference.ReviewSelection{Mode: reference.ReviewIDs, IDs: []ids.UUID{created.Entry.ID}},
	})
	if err != nil || result.Changed != 1 {
		t.Fatal(result, err)
	}
	if a, b := f.link(t, "shop-a", "p1"), f.link(t, "shop-b", "p1"); a != first || b != second {
		t.Fatal(a, b)
	}
	if pending, err := projection.PendingItems(ctx, 10); err != nil || len(pending) != 0 {
		t.Fatal(pending, err)
	}
	docs, err := projection.ItemPage(ctx, 0, 10)
	if err != nil || len(docs) != 2 || docs[0].Item.SellersCount != 2 || docs[1].Item.Brand != nil {
		t.Fatal(docs, err)
	}
	brand := docs[0].Item.Brand
	if brand == nil || brand.ID == nil || *brand.ID != string(created.Entry.ID) {
		t.Fatal(brand)
	}
}
