package catalog_test

import (
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
)

// Контрольную цифру проверяем до дополнения, внутренние коды исключаем даже с верной суммой.
func TestItemBarcodeAndBrand(t *testing.T) {
	for _, code := range []string{"0000000000000", "2000000000008", "4006381333932", "no-code"} {
		if got := catalog.ItemBarcode(code); got != "" {
			t.Fatalf("непригодный GTIN %q принят как %q", code, got)
		}
	}
	code := catalog.ItemBarcode("4006381333931")
	if code != "04006381333931" {
		t.Fatal(code)
	}
	candidates := catalog.ItemCandidates{Barcodes: []catalog.ItemCandidate{{ID: 42, Barcode: code, BrandKey: "acme"}}}
	input := catalog.ItemInput{BrandKey: "acme", Content: catalog.ItemContent{Barcodes: []string{code}}}
	if d := catalog.AssignItem(input, candidates); d.ID != 42 {
		t.Fatal(d)
	}
	input.BrandKey = "other"
	if d := catalog.AssignItem(input, candidates); d.ID != 0 || len(d.Barcodes) != 0 {
		t.Fatal(d)
	}
}
