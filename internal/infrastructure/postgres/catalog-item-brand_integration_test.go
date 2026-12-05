//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/random"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func TestCatalogItemProjectionOnlyIncludesConfirmedBrand(t *testing.T) {
	ctx := context.Background()
	f := newItemTestFixture(t)
	service := appreference.NewService(f.uow, fake.NewClock(at(0)), random.IDs{}, nil, appreference.Config{})
	for _, seed := range []struct {
		product ids.ProductID
		name    string
		model   string
		status  reference.Status
	}{
		{product: "p1", name: "Кандидат", model: "A1", status: reference.StatusCandidate},
		{product: "p2", name: "Канон", model: "A2", status: reference.StatusConfirmed},
	} {
		if _, err := service.Create(ctx, appreference.CreateCommand{
			Dictionary: reference.BrandDictionary,
			Name:       seed.name,
			Status:     seed.status,
		}); err != nil {
			t.Fatal(err)
		}
		f.apply(t, itemTestEvent("shop-a", seed.product, seed.name, seed.model, 0, 1))
	}
	projection := postgres.NewItemProjection(postgres.Single(f.pool), itemTestImageOrigin)
	docs, err := projection.ItemPage(ctx, 0, 10)
	if err != nil || len(docs) != 2 {
		t.Fatal(docs, err)
	}
	if docs[0].Item.Brand != nil || docs[1].Item.Brand == nil || docs[1].Item.Brand.ID == nil ||
		docs[1].Item.Brand.Name != "Канон" {
		t.Fatalf("бренды в индексе товаров: %+v, %+v", docs[0].Item.Brand, docs[1].Item.Brand)
	}
	f.tx(t, func(ctx context.Context, tx ports.Tx) error {
		keys, err := tx.Reference().ConfirmedKeys(ctx, reference.BrandDictionary, []string{"кандидат", "канон"})
		if err == nil && (len(keys) != 1 || !keys["канон"]) {
			t.Errorf("подтверждённые написания: %v", keys)
		}
		return err
	})
}
