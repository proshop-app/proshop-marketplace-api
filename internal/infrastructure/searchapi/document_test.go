package searchapi

import (
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

func TestTileDocumentKeepsBaseAndMemberOverrides(t *testing.T) {
	at := time.Date(2026, 11, 28, 15, 0, 0, 0, time.FixedZone("МСК", 3*60*60))
	const price = 9007199254740993
	itemID, count := "42", 2
	first := ports.OfferDocument{TenantID: "t1", ProductID: "p1", ItemID: &itemID, SellersCount: &count, Price: price}
	second := ports.OfferDocument{TenantID: "t1", ProductID: "p2", Price: price}
	doc, err := toDocument(ports.OfferDocument{
		UpdatedAt: at,
		Tile: &ports.TileDocument{
			Key:     "tile",
			Members: []ports.OfferDocument{first, second},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !doc.Visible || doc.UpdatedAt.Location() != time.UTC || !doc.UpdatedAt.Equal(at) || doc.Tile.Key != "tile" {
		t.Fatalf("неверная оболочка плитки: %+v", doc)
	}
	if string(doc.Tile.Base["price"]) != "9007199254740993" || string(doc.Tile.Base["assets"]) != "[]" ||
		string(doc.Tile.Base["itemId"]) != `"42"` {
		t.Fatalf("неверная основа плитки: %v", doc.Tile.Base)
	}
	members := doc.Tile.Members
	if len(members) != 2 || len(members[0]) != 0 || len(members[1]) != 2 ||
		string(members[1]["productId"]) != `"p2"` || string(members[1]["itemId"]) != "null" {
		t.Fatalf("неверные переопределения плитки: %v", members)
	}
}
