package searchapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

func TestIdentityDocumentRoundTrip(t *testing.T) {
	itemID, count := "42", 2
	source := ports.OfferDocument{
		TileKey:      "card",
		ItemID:       &itemID,
		SellersCount: &count,
		VariantKey:   "exact:9780306406157",
	}
	document, err := toDocument(source)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	var wire offerDocument
	if strings.Contains(string(raw), "sellersCount") {
		t.Fatal("счётчик попал в запись плитки")
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	wire.SellersCount = &count
	restored, err := fromDocument(wire)
	if restored.TileKey != source.TileKey {
		t.Fatal("ключ карточки потерян при передаче", restored)
	}
	if err != nil || restored.ItemID == nil || *restored.ItemID != itemID || restored.VariantKey != source.VariantKey ||
		restored.SellersCount == nil || *restored.SellersCount != count {
		t.Fatal(restored, err)
	}
}
