//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/pgtest"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func TestShopOfferVisibilitySharesDirectoryRevision(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Pool(t)
	uow := postgres.NewUnitOfWork(pool)
	seedDirectoryStores(t, pool, 2, 9)
	previous := readDirectory(t, uow, 0).Revision

	update := func(source ports.ShopVisibilitySource, available bool, expectedRevision int64, hidden bool) {
		t.Helper()
		if err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
			cards := tx.StoreCards()
			if _, err := cards.SetOfferVisibility(ctx, "shop-1", source, available); err != nil {
				return err
			}
			actual, err := cards.OfferVisibility(ctx, "shop-1")
			if err != nil || actual.Revision != expectedRevision || actual.Hidden != hidden {
				return fmt.Errorf("дельта видимости: %+v, %w", actual, err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	update(ports.ShopVisibilityParticipant, false, previous+1, true)
	update(ports.ShopVisibilityRegistry, false, previous+1, true)
	update(ports.ShopVisibilityParticipant, true, previous+1, true)
	if err := saveDirectoryStore(ctx, uow, directoryStoreRecord(1, 100)); err != nil {
		t.Fatal(err)
	}
	delta := readDirectory(t, uow, previous)
	if delta.Revision != previous+1 || len(delta.Items) != 0 || !slices.Equal(delta.Removed, []ids.TenantID{"shop-1"}) {
		t.Fatalf("сводка восстанавливает скрытую карточку: %+v", delta)
	}
	update(ports.ShopVisibilityRegistry, true, previous+2, false)
}
