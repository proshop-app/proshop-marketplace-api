package searchapi

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

func TestOfferBatchCarriesRankingFieldsAndContractVersion(t *testing.T) {
	batch, err := nextOfferBatch([]ports.OfferDocument{
		{SalesCount: 0},
		{SalesCount: 9007199254740993, FirstPublishedAt: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(batch)
	if err != nil || batch.ContractVersion != contractVersion ||
		!bytes.Contains(raw, []byte(`"salesCount":0`)) ||
		!bytes.Contains(raw, []byte(`"salesCount":9007199254740993`)) ||
		!bytes.Contains(raw, []byte(`"firstPublishedAt":"2026-12-08T00:00:00Z"`)) {
		t.Fatalf("неверный контракт ранжирования: %s, %v", raw, err)
	}
	if _, err := toDocument(ports.OfferDocument{SalesCount: -1}); err == nil {
		t.Fatal("принято отрицательное число продаж")
	}
}
