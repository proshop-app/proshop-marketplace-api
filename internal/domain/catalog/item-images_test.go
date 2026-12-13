package catalog_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
)

func TestCardGalleryKeepsOnlyProductKeys(t *testing.T) {
	const front = "shop/products/front|2.webp"
	const back = "shop/products/back|1.webp"
	assets := []string{
		back,
		"https://bucket.example/shop/products/no.jpg",
		"http://bucket.example/shop/products/no.jpg",
		"//outside.example/shop/products/no.jpg",
		"/images/shop/products/no.jpg",
		"images/shop/products/no.jpg",
		"data:image/png;base64/no.jpg",
		"shop/products/../no.jpg",
		"shop/private/no.jpg",
		"shop/products/front|2@md.webp",
		front,
	}
	got := catalog.CardGallery(front, assets)
	if !slices.Equal(got.Images, []string{front, back}) || got.ImageURL == nil || *got.ImageURL != front {
		t.Fatal(got)
	}
	got = catalog.CardGallery("blob:https://outside.example/id", nil)
	if got.Images == nil || len(got.Images) != 0 || got.ImageURL != nil {
		t.Fatal(got)
	}
}

func TestValidItemImageRejectsAddresses(t *testing.T) {
	for _, value := range []string{
		"",
		"https://shop.storage.yandexcloud.net/shop/products/a.webp",
		"/images/shop/products/a.webp",
		"shop/products",
		"shop/products/a b.webp",
		"shop\\products\\a.webp",
		"shop/products/" + strings.Repeat("a", 2048),
	} {
		if catalog.ValidItemImage(value) {
			t.Fatal(value)
		}
	}
	if !catalog.ValidItemImage("shop/products/sku/a|1.webp") {
		t.Fatal("ключ оригинала отклонён")
	}
}
