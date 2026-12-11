//go:build integration

package searchapi_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

func TestOfferByURLThroughSearchClient(t *testing.T) {
	index := testSearchIndex(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	generation, err := index.NewGeneration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	representative := ports.OfferDocument{
		ID:          "t1~p1",
		TenantID:    "t1",
		ProductID:   "p1",
		SellerSlug:  "shop",
		SellerName:  "Магазин",
		Name:        "Товар",
		CategoryID:  "leaf",
		URL:         "first-variant",
		Price:       12345,
		BasePrice:   12345,
		Description: "Описание",
		Version:     1,
		UpdatedAt:   time.Unix(100, 0).UTC(),
		Visible:     true,
		Listed:      true,
	}
	member := representative
	member.ID, member.ProductID, member.URL = "t1~p2", "p2", "second-variant"
	member.Price, member.Description = 23456, "Описание варианта"
	member.Assets = []string{"variant/front.webp", "variant/back.webp"}
	member.TileKey = representative.ProductID
	tile := singleOfferTile(representative)
	tile.Tile.Members = append(tile.Tile.Members, member)

	hidden := ports.OfferDocument{
		ID:         "t1~p3",
		TenantID:   "t1",
		ProductID:  "p3",
		UpdatedAt:  representative.UpdatedAt,
		Version:    1,
		SellerSlug: "shop",
		URL:        "hidden-variant",
	}
	hiddenTile := hidden
	hiddenTile.ID, hiddenTile.ProductID, hiddenTile.URL = "t1~p4", "p4", "hidden-tile"

	other := member
	other.ID, other.TenantID, other.SellerSlug = "t2~p2", "t2", "other"
	other.TileKey = ""
	docs := []ports.OfferDocument{
		tile,
		singleOfferTile(other),
		offerAddressDocument(representative),
		offerAddressDocument(member),
		offerAddressDocument(other),
		offerAddressDocument(hidden),
		offerAddressDocument(hiddenTile),
	}
	if err := index.PutGeneration(ctx, generation, docs); err != nil {
		t.Fatal(err)
	}
	if err := index.Activate(ctx, generation); err != nil {
		t.Fatal(err)
	}

	byID, found, err := index.Get(ctx, member.ID)
	if err != nil || !found || byID.Description != member.Description ||
		!reflect.DeepEqual(byID.Assets, member.Assets) {
		t.Fatal(byID, found, err)
	}
	byURL, found, err := index.GetByURL(ctx, "shop", "second-variant")
	if err != nil || !found || !reflect.DeepEqual(byURL, byID) {
		t.Fatal(byURL, byID, found, err)
	}
	byURL, found, err = index.GetByURL(ctx, "other", "second-variant")
	if err != nil || !found || byURL.ID != other.ID {
		t.Fatal(byURL, found, err)
	}
	for _, url := range []string{"hidden-variant", "hidden-tile"} {
		if doc, found, err := index.GetByURL(ctx, "shop", url); !found || err != nil || doc.Visible || doc.ID != "" {
			t.Fatalf("скрытый адрес %q: %v, %v, %v", url, doc, found, err)
		}
	}
	if doc, found, err := index.GetByURL(ctx, "other", "variant"); found || err != nil {
		t.Fatal(doc, found, err)
	}
	visibility := ports.ShopOfferVisibility{
		TenantID: "t1",
		Revision: 1,
		Hidden:   true,
	}
	if err := index.SetShopVisibility(ctx, visibility); err != nil {
		t.Fatal(err)
	}
	if doc, found, err := index.GetByURL(ctx, "shop", member.URL); !found || err != nil || doc.Visible || doc.ID != "" {
		t.Fatal(doc, found, err)
	}
}

func offerAddressDocument(offer ports.OfferDocument) ports.OfferDocument {
	offer.AddressOnly = true
	return offer
}
