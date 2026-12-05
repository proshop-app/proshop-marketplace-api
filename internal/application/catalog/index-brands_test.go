package catalog_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func TestOfferIndexOnlyIncludesConfirmedBrand(t *testing.T) {
	ctx := context.Background()
	store, index, clock := fake.NewStore(), fake.NewIndex(), fake.NewClock(t1)
	seedSeller(store, "t1", participant.TenantActive, true)
	store.SeedReferenceDictionary(reference.DictionaryState{
		Code:       reference.BrandDictionary,
		Kind:       reference.KindOpen,
		AliasKinds: reference.AliasKinds,
		Limits:     reference.DefaultLimits(),
	})
	registry := appreference.NewService(store, clock, &fake.IDs{}, nil, appreference.Config{})
	for _, item := range []struct {
		status reference.Status
		id     ids.ProductID
		name   string
	}{
		{id: "candidate", name: "Предложенный", status: reference.StatusCandidate},
		{id: "unknown", name: "Неизвестный"},
		{id: "confirmed", name: "Подтверждённый", status: reference.StatusConfirmed},
	} {
		if item.status != "" {
			_, err := registry.Create(ctx, appreference.CreateCommand{
				Dictionary: reference.BrandDictionary,
				Name:       item.name,
				Status:     item.status,
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		assertIndexedBrand(t, store, index, clock, item.id, item.name, item.status == reference.StatusConfirmed)
	}
}

func assertIndexedBrand(
	t *testing.T, store *fake.Store, index *fake.Index, clock *fake.Clock, id ids.ProductID, name string, want bool,
) {
	t.Helper()
	snap := snapshot("t1", id, 1, t0)
	snap.Card.Publication.Attributes = map[string]json.RawMessage{"brand": json.RawMessage(`"` + name + `"`)}
	snap.Card.Publication.AttributeSearchTerms = map[string][]string{"brand": {name}}
	snap.Card.Publication.AttributeFacetValues = map[string][]string{"brand": {name}}
	product, err := catalog.NewProduct(snap, t0)
	if err != nil {
		t.Fatal(err)
	}
	product.MarkSaved()
	state := product.State()
	state.Card.VariantKey = "s1:brand-id"
	store.SeedProduct(state)
	store.SeedVerdict(moderation.VerdictState{
		TenantID:  "t1",
		ProductID: id,
		Status:    moderation.Allowed,
		Version:   1,
	})
	if err := indexer(store, index, clock).SyncOffer(context.Background(), "t1", id); err != nil {
		t.Fatal(err)
	}
	doc, ok := index.Doc("t1~" + string(id))
	if !ok || !doc.Visible {
		t.Fatal(doc)
	}
	if _, present := doc.Attributes["brand"]; present != want ||
		(len(doc.AttributeFacetValues["brand"]) > 0) != want || (len(doc.AttributeSearchTerms["brand"]) > 0) != want ||
		doc.VariantKey != state.Card.VariantKey {
		t.Fatalf("поля бренда в индексе для %s: %+v", id, doc)
	}
}
