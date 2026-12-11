// Package catalogfixture готовит сценарии чтения с прогретой таксономией.
package catalogfixture

import (
	"context"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

// NewCatalogQueries прогревает неизменяемый снимок по тому же контракту, что и старт процесса.
func NewCatalogQueries(
	uow ports.UnitOfWork, index ports.OfferIndex, platform ports.PlatformAPI,
	interests ports.BuyerInterests,
	recommendations ports.RecommendationOffers, clock ports.Clock) *appcatalog.Queries {
	queries := appcatalog.NewQueries(uow, index, platform, interests, recommendations, clock, nil)
	if uow == nil {
		return queries
	}
	load := func(ctx context.Context, _ int64) (taxonomy.Definition, error) {
		var d taxonomy.Definition
		err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
			var err error
			d, err = tx.Taxonomy().Current(ctx)
			return err
		})
		return d, err
	}
	err := queries.RefreshTaxonomyDisplay(context.Background(), load)
	if err != nil {
		panic(err)
	}
	return queries
}
