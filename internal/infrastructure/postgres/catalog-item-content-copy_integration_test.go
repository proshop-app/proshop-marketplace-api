//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
)

const setItemCopyPermission = `UPDATE participants SET allow_content_copy=$2 WHERE tenant_id=$1`

func TestCatalogItemCopyPermissionSwitchesSource(t *testing.T) {
	f := newItemTestFixture(t)
	ctx := context.Background()
	creator := itemTestEvent("shop-b", "p1", "Acme", "K12", 0, 1)
	creator.Snapshot.Card.Image = "shop-b/products/front.webp"
	creator.Snapshot.Card.Description = "Описание создателя"
	f.apply(t, creator)
	testItemExec(t, f.pool, seedItemVerdict, "shop-b", "p1", at(1))

	other := itemTestEvent("shop-a", "p1", "Acme", "K12", 0, 1)
	other.Snapshot.Card.Image = "shop-a/products/front.webp"
	other.Snapshot.Card.Description = "Описание другого магазина"
	f.apply(t, other)
	testItemExec(t, f.pool, seedItemVerdict, "shop-a", "p1", at(1))
	f.apply(t, itemTestEvent("shop-c", "p2", "Acme", "K13", 0, 1))

	pool := core.Single(f.pool)
	projection := postgres.NewItemProjection(pool, itemTestImageOrigin)
	authorization := catalogitem.NewContentCopy(postgres.NewItemContentSource(pool, itemTestImageOrigin))
	number := strconv.FormatInt(f.link(t, "shop-b", "p1").item, 10)
	creatorImage := itemTestImageOrigin + "/" + creator.Snapshot.Card.Image
	alternateImage := itemTestImageOrigin + "/" + other.Snapshot.Card.Image

	docs, err := projection.PendingItems(ctx, 100)
	if err != nil || len(docs) != 2 {
		t.Fatal(docs, err)
	}
	initial := docs[0].Item
	if initial.AllowContentCopy || initial.Description != nil || len(initial.Images) != 0 ||
		initial.ImageURL == nil || *initial.ImageURL != creatorImage {
		t.Fatalf("товар без разрешения: %+v", initial)
	}
	if err := projection.ConfirmItems(ctx, docs); err != nil {
		t.Fatal(err)
	}

	testItemExec(t, f.pool, setItemCopyPermission, "shop-a", true)
	assertCopyAuthorization(t, authorization, number, alternateImage, true)
	assertCopyAuthorization(t, authorization, number, creatorImage, false)
	alternate := refreshedItemDocument(t, projection, number)
	assertItemCopySource(t, alternate, "shop-a", other.Snapshot.Card.Description, alternateImage)

	testItemExec(t, f.pool, setItemCopyPermission, "shop-b", true)
	primary := refreshedItemDocument(t, projection, number)
	assertItemCopySource(t, primary, "shop-b", creator.Snapshot.Card.Description, creatorImage)
	if primary.Name != initial.Name || primary.CategoryID != initial.CategoryID || *primary.Model != *initial.Model {
		t.Fatalf("изменились общие данные: %+v", primary)
	}

	testItemExec(t, f.pool, setItemCopyPermission, "shop-b", false)
	assertCopyAuthorization(t, authorization, number, creatorImage, false)
	assertCopyAuthorization(t, authorization, number, alternateImage, true)
	again := refreshedItemDocument(t, projection, number)
	assertItemCopySource(t, again, "shop-a", other.Snapshot.Card.Description, alternateImage)

	testItemExec(t, f.pool, setItemCopyPermission, "shop-a", false)
	assertCopyAuthorization(t, authorization, number, alternateImage, false)
	closed := refreshedItemDocument(t, projection, number)
	if closed.AllowContentCopy || closed.ContentSourceTenantID != "" || closed.Description != nil ||
		len(closed.Images) != 0 || closed.ImageURL == nil || *closed.ImageURL != creatorImage {
		t.Fatalf("товар после отзыва: %+v", closed)
	}
}

func refreshedItemDocument(t *testing.T, projection *postgres.ItemProjection, number string) *ports.IndexItem {
	t.Helper()
	if err := projection.RefreshItemPermissions(context.Background(), 100); err != nil {
		t.Fatal(err)
	}
	docs, err := projection.PendingItems(context.Background(), 100)
	if err != nil || len(docs) != 1 || docs[0].ItemID != number || docs[0].Item == nil {
		t.Fatalf("ожидается одна изменённая запись %s: %v, %v", number, docs, err)
	}
	if err := projection.ConfirmItems(context.Background(), docs); err != nil {
		t.Fatal(err)
	}
	return docs[0].Item
}

func assertItemCopySource(t *testing.T, item *ports.IndexItem, shop, description, image string) {
	t.Helper()
	if !item.AllowContentCopy || item.ContentSourceTenantID != shop || item.Description == nil ||
		*item.Description != description || !slices.Equal(item.Images, []string{image}) {
		t.Fatalf("ожидается содержимое %s: %+v", shop, item)
	}
}

func assertCopyAuthorization(t *testing.T, service *catalogitem.ContentCopy, number, image string, want bool) {
	t.Helper()
	allowed, err := service.AllowsImages(context.Background(), number, []string{image})
	if err != nil || allowed != want {
		t.Fatalf("проверка %s: %v, %v", image, allowed, err)
	}
}

func TestCatalogItemCopyPermissionRefreshPagesOnlyShopItems(t *testing.T) {
	f := newItemTestFixture(t)
	ctx := context.Background()
	f.apply(t, itemTestEvent("shop-a", "p1", "Acme", "A12", 0, 1))
	f.apply(t, itemTestEvent("shop-b", "p2", "Acme", "B12", 0, 1))
	f.apply(t, itemTestEvent("shop-a", "p3", "Acme", "A13", 0, 1))
	projection := postgres.NewItemProjection(core.Single(f.pool), itemTestImageOrigin)

	docs, err := projection.PendingItems(ctx, 10)
	if err != nil || len(docs) != 3 {
		t.Fatal(docs, err)
	}
	if err := projection.ConfirmItems(ctx, docs); err != nil {
		t.Fatal(err)
	}
	testItemExec(t, f.pool, setItemCopyPermission, "shop-a", true)

	for _, itemID := range []int64{f.link(t, "shop-a", "p1").item, f.link(t, "shop-a", "p3").item} {
		if err := projection.RefreshItemPermissions(ctx, 1); err != nil {
			t.Fatal(err)
		}
		docs, err := projection.PendingItems(ctx, 10)
		if err != nil || len(docs) != 1 || docs[0].ItemID != strconv.FormatInt(itemID, 10) {
			t.Fatalf("страница %d: %v, %v", itemID, docs, err)
		}
		if err := projection.ConfirmItems(ctx, docs); err != nil {
			t.Fatal(err)
		}
	}

	if err := projection.RefreshItemPermissions(ctx, 1); err != nil {
		t.Fatal(err)
	}
	docs, err = projection.PendingItems(ctx, 10)
	if err != nil || len(docs) != 0 {
		t.Fatal(docs, err)
	}
}
