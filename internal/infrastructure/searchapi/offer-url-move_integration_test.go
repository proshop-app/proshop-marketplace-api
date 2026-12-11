//go:build integration

package searchapi_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/searchapi"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

func TestOfferURLSurvivesTileMove(t *testing.T) {
	index := testSearchIndex(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	member := ports.OfferDocument{
		ID:         "move-shop~p1",
		TenantID:   "move-shop",
		ProductID:  "p1",
		SellerSlug: "move-shop",
		TileKey:    "former",
		Name:       "Товар",
		CategoryID: "leaf",
		URL:        "variant",
		Price:      100,
		BasePrice:  100,
		Version:    1,
		UpdatedAt:  time.Unix(100, 0).UTC(),
		Visible:    true,
		Listed:     true,
	}
	before := moveURLTile(member, "former", 10)
	generation, err := index.NewGeneration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial := []ports.OfferDocument{before, offerAddressDocument(member)}
	if err := index.PutGeneration(ctx, generation, initial); err != nil {
		t.Fatal(err)
	}
	if err := index.Activate(ctx, generation); err != nil {
		t.Fatal(err)
	}
	check := func() error {
		doc, found, err := index.GetByURL(ctx, member.SellerSlug, member.URL)
		if err != nil {
			return err
		}
		if !found || !doc.Visible || doc.ID != member.ID {
			return fmt.Errorf("адрес %q: найден=%v, видим=%v, ID=%q", member.URL, found, doc.Visible, doc.ID)
		}
		return nil
	}
	if err := check(); err != nil {
		t.Fatal(err)
	}
	stop := readDuringURLMove(t, check)
	defer stop()
	moved := member
	moved.Version++
	moved.Description = "После переезда"
	moved.TileKey = "next"
	after := moveURLTile(moved, "next", 2)
	if err := index.Put(ctx, []ports.OfferDocument{after, offerAddressDocument(moved)}); err != nil {
		t.Fatal(err)
	}
	// Старая плитка всё ещё содержит вариант. Новая уже прошла refresh.
	assertMovedOfferURL(ctx, t, index, moved)

	empty := moveURLTile(member, "former", 11)
	empty.Tile.Members = nil
	empty.Visible = false
	if err := index.Put(ctx, []ports.OfferDocument{empty, before, offerAddressDocument(member)}); err != nil {
		t.Fatal(err)
	}
	assertMovedOfferURL(ctx, t, index, moved)
	// Обратный переезд доставляет очистку прежней плитки первой.
	emptyNext := moveURLTile(moved, "next", 3)
	emptyNext.Tile.Members = nil
	emptyNext.Visible = false
	if err := index.Put(ctx, []ports.OfferDocument{emptyNext}); err != nil {
		t.Fatal(err)
	}
	assertMovedOfferURL(ctx, t, index, moved)
	returned := moved
	returned.Version++
	returned.TileKey = "former"
	returned.Description = "После возврата"
	if err := index.Put(ctx, []ports.OfferDocument{
		moveURLTile(returned, "former", 12),
		offerAddressDocument(returned),
	}); err != nil {
		t.Fatal(err)
	}
	stop()
	assertMovedOfferURL(ctx, t, index, returned)
	assertOfferURLCollision(ctx, t, index, returned)
}

func moveURLTile(member ports.OfferDocument, key string, version int64) ports.OfferDocument {
	member.TileKey = key
	tile := singleOfferTile(member)
	tile.ID = member.TenantID + "~" + ports.TileDocumentPrefix + key
	tile.ProductID = ports.TileDocumentPrefix + key
	tile.SellerSlug = member.SellerSlug
	tile.Version = version
	tile.Tile.Key = key
	return tile
}

func assertMovedOfferURL(ctx context.Context, t *testing.T, index *searchapi.Index, member ports.OfferDocument) {
	t.Helper()
	doc, found, err := index.GetByURL(ctx, member.SellerSlug, member.URL)
	if err != nil || !found || doc.ID != member.ID || doc.Description != member.Description {
		t.Fatalf(
			"адрес после записи новой плитки: найден=%v, ID=%q, описание=%q, ошибка=%v",
			found,
			doc.ID,
			doc.Description,
			err,
		)
	}
	byID, found, err := index.Get(ctx, member.ID)
	if err != nil || !found || byID.Description != member.Description {
		t.Fatalf("карточка SKU по ID после записи: найдена=%v, описание=%q, ошибка=%v", found, byID.Description, err)
	}
}

func assertOfferURLCollision(ctx context.Context, t *testing.T, index *searchapi.Index, member ports.OfferDocument) {
	t.Helper()
	other := offerAddressDocument(member)
	other.ID, other.ProductID = "move-shop~p2", "p2"
	if err := index.Put(ctx, []ports.OfferDocument{other}); err != nil {
		t.Fatal(err)
	}
	_, found, err := index.GetByURL(ctx, member.SellerSlug, member.URL)
	if found || !errors.Is(err, searchapi.ErrUnavailable) {
		t.Fatalf("коллизия разных SKU: найден=%v, ошибка=%v", found, err)
	}
	other.Version++
	other.URL, other.SellerSlug, other.Visible, other.Listed = "", "", false, false
	if err := index.Put(ctx, []ports.OfferDocument{other}); err != nil {
		t.Fatal(err)
	}
	assertMovedOfferURL(ctx, t, index, member)
}

func readDuringURLMove(t *testing.T, check func() error) func() {
	t.Helper()
	stop := make(chan struct{})
	started := make(chan struct{})
	done := make(chan error, 1)
	read := func() error {
		close(started)
		for {
			select {
			case <-stop:
				return nil
			default:
				if err := check(); err != nil {
					return err
				}
			}
		}
	}
	safego.Run("чтение адреса при переносе", read, func(err error) { done <- err })
	<-started
	finished := false
	return func() {
		if finished {
			return
		}
		finished = true
		close(stop)
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}
