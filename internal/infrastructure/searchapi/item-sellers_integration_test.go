//go:build integration

package searchapi_test

import (
	"context"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

func TestItemSellersThroughSearchClient(t *testing.T) {
	index := testSearchIndex(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	generation, err := index.NewGeneration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	itemID := "42"
	offers := make([]ports.OfferDocument, 0, 3)
	for _, tenant := range []string{"t1", "t2", "t3"} {
		offers = append(offers, singleOfferTile(ports.OfferDocument{
			ID:           tenant + "~p1",
			TenantID:     tenant,
			ProductID:    "p1",
			ItemID:       &itemID,
			SellerName:   "Магазин",
			SellerSlug:   tenant,
			Name:         "Товар",
			CategoryID:   "leaf",
			CategoryPath: []string{"leaf"},
			Price:        12345,
			BasePrice:    12345,
			UpdatedAt:    time.Unix(100, 0).UTC(),
			Version:      1,
			Visible:      true,
			Listed:       true,
		}))
	}
	if err := index.PutGeneration(ctx, generation, offers); err != nil {
		t.Fatal(err)
	}
	if err := index.Activate(ctx, generation); err != nil {
		t.Fatal(err)
	}
	if ready, err := index.Exists(ctx); err != nil || !ready {
		t.Fatal(ready, err)
	}
	query := ports.ItemSellersQuery{ItemID: itemID, ExcludeTenantID: "t1", Limit: 1}
	first, err := index.ItemSellers(ctx, query)
	if err != nil || len(first.Shops) != 1 || first.Shops[0].OfferID.String() != "t2~p1" || first.NextAfter != "t2" {
		t.Fatal(first, err)
	}
	query.After = first.NextAfter
	second, err := index.ItemSellers(ctx, query)
	if err != nil || len(second.Shops) != 1 || second.Shops[0].OfferID.String() != "t3~p1" ||
		second.Shops[0].MinPrice.Kopecks() != 12345 || second.NextAfter != "" {
		t.Fatal(second, err)
	}
}
