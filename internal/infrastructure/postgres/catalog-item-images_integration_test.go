//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const clearTestItemImages = `UPDATE catalog_items SET
    content=content || '{"images":[],"imageUrl":null}'::jsonb,
    index_pending=false
WHERE id=$1`

const readTestItemContent = `SELECT content::text FROM catalog_items WHERE id=$1`

// Запись прежнего формата: галерея с адресами бакета вместо ключей.
const addressTestItemImages = `UPDATE catalog_items SET
    content=content || '{"images":["https://bucket.example/shop-b/products/back.webp"],
        "imageUrl":"https://bucket.example/shop-b/products/back.webp"}'::jsonb,
    index_pending=false
WHERE id=$1`

func TestCatalogItemCreatorImages(t *testing.T) {
	f := newItemTestFixture(t)
	ctx := context.Background()
	creator := itemTestEvent("shop-b", "p1", "Acme", "K12", 0, 1)
	creator.Snapshot.Card.Image = "shop-b/products/front|2.webp"
	creator.Snapshot.Card.Assets = []string{"shop-b/products/back.webp", creator.Snapshot.Card.Image}
	f.apply(t, creator)
	testItemExec(t, f.pool, seedItemVerdict, "shop-b", "p1", at(1))
	testItemExec(t, f.pool, setItemCopyPermission, "shop-b", true)
	other := itemTestEvent("shop-a", "p1", "Acme", "K12", 0, 1)
	other.Snapshot.Card.Image = "shop-a/products/other.webp"
	f.apply(t, other)
	b := f.link(t, "shop-b", "p1")
	a := f.link(t, "shop-a", "p1")
	if a.item != b.item || a.source != "exact_match" || b.source != "created" {
		t.Fatal(a, b)
	}
	projection := postgres.NewItemProjection(core.Single(f.pool))
	docs, err := projection.PendingItems(ctx, 10)
	if err != nil || len(docs) != 1 || docs[0].Item == nil {
		t.Fatal(docs, err)
	}
	// документ записи несёт ключи оригиналов: картинку фронт берёт через /images/<ключ>
	want := []string{
		"shop-b/products/front|2.webp",
		"shop-b/products/back.webp",
	}
	item := docs[0].Item
	if !slices.Equal(item.Images, want) || item.ImageURL == nil || *item.ImageURL != want[0] {
		t.Fatal(item)
	}
	second := itemTestEvent("shop-c", "p2", "Acme", "K13", 0, 1)
	second.Snapshot.Card.Assets = []string{"shop-c/products/side.webp"}
	f.apply(t, second)
	testItemExec(t, f.pool, seedItemVerdict, "shop-c", "p2", at(1))
	testItemExec(t, f.pool, setItemCopyPermission, "shop-c", true)
	testItemExec(t, f.pool, clearTestItemImages, f.link(t, "shop-c", "p2").item)
	testItemExec(t, f.pool, addressTestItemImages, b.item)
	store := postgres.NewItemImages(f.pool)
	after, n, err := appcatalog.BackfillItemImagePage(ctx, store, ids.OfferID{}, 1)
	if err != nil || n != 0 || after.Tenant != "shop-a" {
		t.Fatal(after, n, err)
	}
	next, n, err := appcatalog.BackfillItemImagePage(ctx, store, after, 2)
	if err != nil || n != 2 || next.Tenant != "shop-c" {
		t.Fatal(next, n, err)
	}
	_, n, err = appcatalog.BackfillItemImagePage(ctx, store, after, 2)
	if err != nil || n != 0 {
		t.Fatal(n, err)
	}
	updated, err := projection.PendingItems(ctx, 10)
	if err != nil || len(updated) != 2 || updated[0].Item == nil || updated[0].Revision == docs[0].Revision {
		t.Fatal(updated, err)
	}
	got := updated[1].Item
	if got == nil || !slices.Equal(got.Images, []string{"shop-c/products/side.webp"}) {
		t.Fatal(updated[1])
	}
	item = updated[0].Item
	if !slices.Equal(item.Images, want) || item.ImageURL == nil || *item.ImageURL != want[0] ||
		item.Name != docs[0].Item.Name || item.ID != docs[0].Item.ID {
		t.Fatal(item)
	}
	var stored string
	err = f.pool.QueryRow(ctx, readTestItemContent, b.item).Scan(&stored)
	if err != nil || strings.Contains(stored, "://") {
		t.Fatal("галерея записи хранит адрес вместо ключа", stored, err)
	}
	if a != f.link(t, "shop-a", "p1") || b != f.link(t, "shop-b", "p1") {
		t.Fatal("заполнение галерей изменило связь")
	}
}
