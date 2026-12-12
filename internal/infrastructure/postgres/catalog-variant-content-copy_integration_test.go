//go:build integration

package postgres_test

import (
	"context"
	"encoding/base64"
	"strconv"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/variantref"
)

func TestCatalogVariantContentBatchChecksSourceAndCurrentPermission(t *testing.T) {
	const secret = "fixture-search-token"
	f := newItemTestFixture(t)
	description := "Описание первого SKU"
	first := itemTestEvent("shop-a", "p1", "Acme", "K12", 0, 1)
	first.Snapshot.Card.Image = "shop-a/products/front.webp"
	first.Snapshot.Card.Description = description
	f.apply(t, first)
	testItemExec(t, f.pool, seedItemVerdict, "shop-a", "p1", at(1))
	testItemExec(t, f.pool, setItemCopyPermission, "shop-a", true)

	second := itemTestEvent("shop-b", "p2", "Acme", "K12", 0, 1)
	second.Snapshot.Card.Image = "shop-b/products/other.webp"
	f.apply(t, second)
	testItemExec(t, f.pool, seedItemVerdict, "shop-b", "p2", at(1))
	testItemExec(t, f.pool, setItemCopyPermission, "shop-b", true)

	number := strconv.FormatInt(f.link(t, "shop-a", "p1").item, 10)
	source := postgres.NewItemContentSource(core.Single(f.pool), itemTestImageOrigin)
	service := catalogitem.NewContentCopy(source)
	service.SetVariantSources(source, secret)
	encode := base64.RawURLEncoding.EncodeToString
	tuple := `[{"code":"volume","kind":"number","value":"10"}]`
	scope := variantref.Scope([]variantref.Axis{{Code: "volume", Type: "number"}})
	var version int64
	if err := f.pool.QueryRow(
		context.Background(),
		"SELECT version FROM catalog_products WHERE tenant_id=$1 AND product_id=$2",
		"shop-a",
		"p1",
	).Scan(&version); err != nil {
		t.Fatal(err)
	}
	ref, err := variantref.New(secret).Seal("shop-b", number, variantref.Source{
		ID:              encode([]byte("shop-a")) + "." + encode([]byte("p1")),
		Tuple:           tuple,
		Version:         version,
		Scope:           scope,
		TaxonomyVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	auth := []catalogitem.VariantCopyRequest{{
		RowKey:      "first",
		SourceRef:   ref,
		Images:      []string{itemTestImageOrigin + "/" + first.Snapshot.Card.Image},
		Description: &description,
	}}
	assertVariantBatch(t, service, number, auth, "")
	auth = append(auth, catalogitem.VariantCopyRequest{
		RowKey:    "wrong",
		SourceRef: ref,
		Images:    []string{itemTestImageOrigin + "/" + second.Snapshot.Card.Image},
	})
	assertVariantBatch(t, service, number, auth, "wrong")
	wrongDescription := "Другое описание"
	auth[1].Images = nil
	auth[1].Description = &wrongDescription
	assertVariantBatch(t, service, number, auth, "wrong")

	testItemExec(t, f.pool, setItemCopyPermission, "shop-a", false)
	assertVariantBatch(t, service, number, auth[:1], "first")
	testItemExec(t, f.pool, setItemCopyPermission, "shop-a", true)
	hide := "UPDATE catalog_products SET deleted=true WHERE tenant_id=$1 AND product_id=$2"
	testItemExec(t, f.pool, hide, "shop-a", "p1")
	assertVariantBatch(t, service, number, auth[:1], "first")
}

func assertVariantBatch(
	t *testing.T, service *catalogitem.ContentCopy, number string, rows []catalogitem.VariantCopyRequest, denied string,
) {
	t.Helper()
	result, err := service.AllowsVariants(context.Background(), "shop-b", number, rows)
	if err != nil || result.Allowed != (denied == "") {
		t.Fatalf("пакет: %+v, %v", result, err)
	}
	if denied != "" && (len(result.Errors) != 1 || result.Errors[0].RowKey != denied) {
		t.Fatalf("ожидается ошибка строки %s: %+v", denied, result)
	}
}
