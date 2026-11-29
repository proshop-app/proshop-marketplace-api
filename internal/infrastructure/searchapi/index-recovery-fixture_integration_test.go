//go:build integration

package searchapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	appmoderation "github.com/proshop-app/proshop-marketplace/internal/application/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	apptaxonomy "github.com/proshop-app/proshop-marketplace/internal/application/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func seedIndexRecoveryCatalog(t *testing.T, uow ports.UnitOfWork, clock ports.Clock, identity *fake.IDs) {
	t.Helper()
	seedIndexRecoveryCatalogSize(t, uow, clock, identity, 20)
}

func seedIndexRecoveryCatalogSize(
	t *testing.T, uow ports.UnitOfWork, clock ports.Clock, identity *fake.IDs, size int,
) {
	t.Helper()
	ctx := context.Background()
	_, err := apptaxonomy.NewService(uow, clock, nil).Apply(ctx, taxonomy.Release{
		Checksum: strings.Repeat("a", 64),
		Version:  1,
		Attributes: []taxonomy.Attribute{
			{Code: "a1", Name: "Атрибут", Type: "string"},
		},
		Schemas: map[string]taxonomy.Schema{"s1": {Attributes: []string{"a1"}}},
		Categories: []taxonomy.Category{
			{ID: "c1", Slug: "c1", Name: "Категория", Schema: "s1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	seedIndexRecoverySeller(t, uow, clock, "t1")
	moderation := appmoderation.NewService(uow, clock, identity, appmoderation.Config{ProbationOffers: 50})
	projector := appcatalog.NewProjector(uow, clock, moderation, "https://bucket.example")
	for first := 1; first <= size; first += 100 {
		last := min(first+99, size)
		events := make([]appcatalog.ProductEvent, 0, last-first+1)
		for n := first; n <= last; n++ {
			product := ids.ProductID(fmt.Sprintf("p%02d", n))
			events = append(events, appcatalog.ProductEvent{Snapshot: recoverySnapshot(product, clock.Now())})
		}
		if err := projector.ApplyProducts(ctx, events); err != nil {
			t.Fatal(err)
		}
	}
}

func seedIndexRecoverySeller(t *testing.T, uow ports.UnitOfWork, clock ports.Clock, id ids.TenantID) {
	t.Helper()
	ctx := context.Background()
	err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		event := participant.RegistryEvent{
			TenantID: id,
			Slug:     string(id),
			Status:   participant.TenantActive,
			At:       clock.Now(),
		}
		tenant, err := participant.NewTenant(event, clock.Now())
		if err != nil {
			return err
		}
		seller, err := participant.New(tenant, "Магазин", clock.Now())
		if err != nil {
			return err
		}
		readiness := participant.CardReadiness{Ready: true}
		if _, err := seller.ApplyStoreCard(participant.Profile{}, readiness, nil, clock.Now()); err != nil {
			return err
		}
		if _, err := seller.ApplyShopSettings(w3PipelineIntegrationDelivery, clock.Now()); err != nil {
			return err
		}
		if _, err := seller.SetTrust(participant.Trusted, clock.Now()); err != nil {
			return err
		}
		if _, err := seller.Enable(clock.Now()); err != nil {
			return err
		}
		if err := tx.Registry().Save(ctx, tenant); err != nil {
			return err
		}
		return tx.Participants().Add(ctx, seller)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func recoverySnapshot(product ids.ProductID, at time.Time) catalog.Snapshot {
	return catalog.Snapshot{
		TenantID:  "t1",
		ProductID: product,
		Revision:  1,
		At:        at,
		Available: 2,
		HasPrice:  true,
		Price:     money.FromKopecks(100),
		BasePrice: money.FromKopecks(100),
		Card: catalog.Card{
			Name:    "Товар",
			Visible: true,
			Marketplace: &taxonomy.Card{
				CategoryID: "c1",
				Published:  true,
				Attributes: map[string]json.RawMessage{"a1": json.RawMessage(`"Значение"`)},
			},
		},
	}
}
