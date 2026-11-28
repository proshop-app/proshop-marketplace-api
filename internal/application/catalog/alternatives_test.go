package catalog_test

import (
	"context"
	"slices"
	"testing"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const alternativesModelKey = "camera:brand:model"

func TestAlternativesSkipsReadsWithoutModelKey(t *testing.T) {
	ctx := context.Background()
	index := fake.NewIndex()
	id := ids.OfferID{Tenant: "own", Product: "p1"}
	source := alternativeDoc(id.Tenant, id.Product, 100, true)
	source.ModelKey = ""
	if err := index.Put(ctx, []ports.OfferDocument{source}); err != nil {
		t.Fatal(err)
	}
	gets := 0
	index.BeforeGet = func(context.Context, string) error {
		gets++
		return nil
	}

	index.BeforeGetMany = func(context.Context, []ids.OfferID) error {
		t.Fatal("лишнее пакетное чтение карточек")
		return nil
	}
	offers := fake.AlternativeOffers(func(context.Context, string, ids.TenantID) (ports.AlternativeSelection, error) {
		t.Fatal("лишний отбор альтернатив")
		return ports.AlternativeSelection{}, nil
	})
	queries := appcatalog.NewAlternativeQueries(index, offers)
	result, err := queries.Alternatives(ctx, id)
	if err != nil || gets != 1 || result.Shops == nil || len(result.Shops) != 0 ||
		result.Total != 0 || result.Truncated {
		t.Fatalf("результат: %+v, чтений: %d, ошибка: %v", result, gets, err)
	}
}

func TestAlternativesGroupsAndSortsShops(t *testing.T) {
	ctx := context.Background()
	index := fake.NewIndex()
	source := alternativeDoc("own", "p1", 99, true)
	unrelated := alternativeDoc("a", "p0", 1, true)
	unrelated.ModelKey = "camera:brand:other"
	docs := []ports.OfferDocument{
		source,
		unrelated,
		alternativeDoc("a", "p1", 200, true),
		{
			ID:       "b~tile",
			TenantID: "b",
			Tile: &ports.TileDocument{
				Members: []ports.OfferDocument{
					alternativeDoc("b", "p1", 10, false),
					alternativeDoc("b", "p2", 200, true),
				},
			},
		},
		alternativeDoc("c", "p1", 100, true),
		alternativeDoc("d", "p1", 5, false),
	}
	if err := index.Put(ctx, docs); err != nil {
		t.Fatal(err)
	}
	checkGroupedAlternatives(t, index)
}

func checkGroupedAlternatives(t *testing.T, index *fake.Index) {
	t.Helper()
	selected := []ids.OfferID{
		{Tenant: "a", Product: "p0"},
		{Tenant: "a", Product: "p1"},
		{Tenant: "b", Product: "p1"},
		{Tenant: "b", Product: "p2"},
		{Tenant: "c", Product: "p1"},
		{Tenant: "d", Product: "p1"},
	}
	gets, selects, batches := 0, 0, 0
	index.BeforeGet = func(context.Context, string) error {
		gets++
		return nil
	}
	index.BeforeGetMany = func(_ context.Context, got []ids.OfferID) error {
		batches++
		if !slices.Equal(got, selected) {
			t.Fatalf("пакет: %v, ожидался %v", got, selected)
		}
		return nil
	}
	selection := fake.AlternativeOffers(func(_ context.Context, modelKey string, exclude ids.TenantID) (
		ports.AlternativeSelection, error,
	) {
		selects++
		if modelKey != alternativesModelKey || exclude != "own" {
			t.Fatalf("модель: %q, исключённый магазин: %q", modelKey, exclude)
		}
		return ports.AlternativeSelection{IDs: selected, Total: 4}, nil
	})
	queries := appcatalog.NewAlternativeQueries(index, selection)
	id := ids.OfferID{Tenant: "own", Product: "p1"}
	result, err := queries.Alternatives(context.Background(), id)
	if err != nil || gets != 1 || selects != 1 || batches != 1 || result.Total != 4 || !result.Truncated {
		t.Fatalf("результат: %+v, чтений: %d/%d/%d, ошибка: %v", result, gets, selects, batches, err)
	}
	var order []string
	for _, shop := range result.Shops {
		order = append(order, shop.TenantID)
	}
	if !slices.Equal(order, []string{"c", "a", "b", "d"}) {
		t.Fatalf("магазины: %v", order)
	}
	shop := result.Shops[2]
	if shop.MinPrice != 200 || !shop.InStock || len(shop.Offers) != 2 || shop.Offers[0].ID != "b~p2" {
		t.Fatalf("магазин с остатком и дешёвым вариантом без остатка: %+v", shop)
	}
}

func alternativeDoc(tenantID ids.TenantID, productID ids.ProductID, price int64, inStock bool) ports.OfferDocument {
	id := ids.OfferID{Tenant: tenantID, Product: productID}
	return ports.OfferDocument{
		ID:        id.String(),
		TenantID:  string(tenantID),
		ProductID: string(productID),
		ModelKey:  alternativesModelKey,
		Price:     price,
		InStock:   inStock,
		Visible:   true,
	}
}
