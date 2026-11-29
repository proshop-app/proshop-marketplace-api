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

const alternativesItemID = "42"

func TestAlternativesGroupsAndSortsShops(t *testing.T) {
	ctx := context.Background()
	index := fake.NewIndex()
	source := alternativeDoc("own", "p1", 99, true)
	docs := []ports.OfferDocument{
		source,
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
		{Tenant: "a", Product: "p1"},
		{Tenant: "b", Product: "p1"},
		{Tenant: "b", Product: "p2"},
		{Tenant: "c", Product: "p1"},
		{Tenant: "d", Product: "p1"},
	}
	selection := fake.AlternativeOffers(func(_ context.Context, id ids.OfferID) (ports.AlternativeSelection, error) {
		if id.Tenant != "own" || id.Product != "p1" {
			t.Fatal(id)
		}
		offers, err := index.GetMany(context.Background(), selected)
		return ports.AlternativeSelection{Offers: offers, Total: 4}, err
	})
	queries := appcatalog.NewAlternativeQueries(selection, &appcatalog.TaxonomyPresentation{})
	id := ids.OfferID{Tenant: "own", Product: "p1"}
	result, err := queries.Alternatives(context.Background(), id)
	if err != nil || result.Total != 4 || result.Truncated {
		t.Fatalf("результат: %+v, ошибка: %v", result, err)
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
		ItemID:    alternativeItemID(alternativesItemID),
		Price:     price,
		InStock:   inStock,
		Visible:   true,
	}
}

func alternativeItemID(value string) *string { return &value }
