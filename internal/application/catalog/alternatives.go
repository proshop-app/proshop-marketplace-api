package catalog

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// AlternativeQueries читает варианты того же товара у других продавцов.
type AlternativeQueries struct {
	offers ports.AlternativeOffers
}

// Alternatives — предложения того же товара у других магазинов.
type Alternatives struct {
	Shops     []AlternativeShop
	Total     int
	Truncated bool
}

// AlternativeShop объединяет видимые варианты одного магазина.
type AlternativeShop struct {
	Offers   []ports.OfferDocument
	TenantID string
	MinPrice int64
	InStock  bool
}

// NewAlternativeQueries подключает индекс карточек и источник видимых предложений.
func NewAlternativeQueries(offers ports.AlternativeOffers) *AlternativeQueries {
	return &AlternativeQueries{offers: offers}
}

// Alternatives читает исходную карточку, видимые идентификаторы и пакет карточек.
func (q *AlternativeQueries) Alternatives(ctx context.Context, id ids.OfferID) (Alternatives, error) {
	selection, err := q.offers.SelectAlternatives(ctx, id)
	if errors.Is(err, catalog.ErrOfferNotFound) {
		return Alternatives{}, err
	}
	if err != nil {
		return Alternatives{}, errs.New(
			errs.Unavailable,
			"catalog.alternatives_unavailable",
			"другие продавцы недоступны",
		).Wrap(err)
	}
	return groupAlternatives(id.Tenant, selection), nil
}

func groupAlternatives(
	tenant ids.TenantID, selection ports.AlternativeSelection,
) Alternatives {
	result := Alternatives{
		Shops:     make([]AlternativeShop, 0, min(selection.Total, ports.MaxAlternativeShops)),
		Total:     selection.Total,
		Truncated: selection.Truncated,
	}
	byShop := make(map[string][]ports.OfferDocument)
	for _, offer := range selection.Offers {
		if !offer.Visible || offer.TenantID == string(tenant) {
			result.Truncated = true
			continue
		}
		byShop[offer.TenantID] = append(byShop[offer.TenantID], offer)
	}
	for tenantID, shopOffers := range byShop {
		slices.SortFunc(shopOffers, compareAlternativeOffers)
		result.Shops = append(result.Shops, AlternativeShop{
			Offers:   shopOffers,
			TenantID: tenantID,
			MinPrice: shopOffers[0].Price,
			InStock:  shopOffers[0].InStock,
		})
	}

	slices.SortFunc(result.Shops, compareAlternativeShops)
	return result
}

func compareAlternativeOffers(a, b ports.OfferDocument) int {
	if a.InStock != b.InStock {
		if a.InStock {
			return -1
		}
		return 1
	}
	return cmp.Or(cmp.Compare(a.Price, b.Price), cmp.Compare(a.ID, b.ID))
}

func compareAlternativeShops(a, b AlternativeShop) int {
	if a.InStock != b.InStock {
		if a.InStock {
			return -1
		}
		return 1
	}
	return cmp.Or(cmp.Compare(a.MinPrice, b.MinPrice), cmp.Compare(a.TenantID, b.TenantID))
}
