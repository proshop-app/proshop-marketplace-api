package catalog_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/testutil/catalogfixture"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func TestOffersOrderVisibilityAndPrices(t *testing.T) {
	store, index, platform := fake.NewStore(), fake.NewIndex(), fake.NewPlatform()
	for _, tenant := range []ids.TenantID{"t1", "t2"} {
		seedSeller(store, tenant, participant.TenantActive, true)
	}
	requested := []ids.OfferID{
		{Tenant: "t2", Product: "p2"},
		{Tenant: "t1", Product: "hidden"},
		{Tenant: "t1", Product: "missing"},
		{Tenant: "t1", Product: "unlisted"},
		{Tenant: "t1", Product: "no-price"},
		{Tenant: "t1", Product: "p1"},
		{Tenant: "t2", Product: "p1"},
	}
	for _, id := range requested {
		if id.Product == "missing" {
			continue
		}
		doc := ports.OfferDocument{
			ID:        id.String(),
			TenantID:  string(id.Tenant),
			ProductID: string(id.Product),
			Visible:   id.Product != "hidden",
			Price:     9000,
			BasePrice: 12000,
			Listed:    id.Product != "unlisted",
		}
		if id.Product == "no-price" {
			doc.Visible = false
		}
		if err := index.Put(context.Background(), []ports.OfferDocument{doc}); err != nil {
			t.Fatal(err)
		}
	}
	queries := catalogfixture.NewCatalogQueries(store, index, platform, nil, nil, fake.NewClock(time.Time{}))
	cards, err := queries.Offers(context.Background(), requested)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(cards))
	for _, card := range cards {
		got = append(got, card.Offer.ID)
		if card.Offer.Price != 9000 || card.Offer.BasePrice != 12000 {
			t.Fatal(card)
		}
	}
	if !reflect.DeepEqual(got, []string{"t2~p2", "t1~unlisted", "t1~p1", "t2~p1"}) {
		t.Fatal(got)
	}

}

func TestOffersIndexFailure(t *testing.T) {
	index := fake.NewIndex()
	failure := errors.New("индекс недоступен")
	index.BeforeGetMany = func(context.Context, []ids.OfferID) error {
		return failure
	}
	queries := catalogfixture.NewCatalogQueries(fake.NewStore(), index, fake.NewPlatform(), nil, nil, nil)
	requested := []ids.OfferID{
		{Tenant: "t1", Product: "p1"},
		{Tenant: "t1", Product: "p2"},
	}
	cards, err := queries.Offers(context.Background(), requested)
	if cards != nil || !errors.Is(err, failure) || errs.CodeOf(err) != errs.Unavailable {
		t.Fatal(cards, err)
	}
}

func TestOffersOneBatch(t *testing.T) {
	index := fake.NewIndex()
	requested := []ids.OfferID{{Tenant: "t1", Product: "p1"}, {Tenant: "t2", Product: "p2"}}
	var calls int
	index.BeforeGetMany = func(_ context.Context, ids []ids.OfferID) error {
		calls++
		if !reflect.DeepEqual(ids, requested) {
			t.Fatal(ids)
		}
		return nil
	}
	queries := catalogfixture.NewCatalogQueries(fake.NewStore(), index, fake.NewPlatform(), nil, nil, nil)
	if _, err := queries.Offers(context.Background(), requested); err != nil || calls != 1 {
		t.Fatal(calls, err)
	}
}
