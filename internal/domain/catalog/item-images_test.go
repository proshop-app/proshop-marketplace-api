package catalog_test

import (
	"slices"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
)

func TestItemGallery(t *testing.T) {
	const bucket catalog.ImageStorageOrigin = "https://bucket.example"
	const front = "https://bucket.example/shop/products/front%7C2.webp"
	const back = "https://bucket.example/shop/products/back%7C1.webp"
	assets := []string{
		"images/shop/products/back|1.webp",
		"/images/shop/products/front%7C2.webp",
		back,
		"http://bucket.example/shop/products/no.jpg",
		"https://outside.example/shop/products/no.jpg",
		"//outside.example/shop/products/no.jpg",
		"data:image/png;base64/no.jpg",
		"/images/shop/%2e%2e/no.jpg",
		"/images/shop/products/wrong%escape",
	}
	got := bucket.Gallery("shop/products/front|2.webp", assets)
	if !slices.Equal(got.Images, []string{front, back}) {
		t.Fatal(got)
	}
	got = bucket.Gallery("", []string{"/images/shop/products/back%7C1.webp", front})
	if !slices.Equal(got.Images, []string{back, front}) {
		t.Fatal(got)
	}
	got = bucket.Gallery("blob:https://outside.example/id", nil)
	if got.Images == nil || len(got.Images) != 0 || got.ImageURL != nil {
		t.Fatal(got)
	}
}
