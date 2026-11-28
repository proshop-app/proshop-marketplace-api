package catalog

import (
	"cmp"
	"context"
	"slices"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// AlternativeQueries читает варианты той же модели у других продавцов.
type AlternativeQueries struct {
	index  ports.OfferCards
	offers ports.AlternativeOffers
}

// Alternatives — предложения той же модели у других магазинов.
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
func NewAlternativeQueries(index ports.OfferCards, offers ports.AlternativeOffers) *AlternativeQueries {
	return &AlternativeQueries{index: index, offers: offers}
}

// Alternatives читает исходную карточку, видимые идентификаторы и пакет карточек.
func (q *AlternativeQueries) Alternatives(ctx context.Context, id ids.OfferID) (Alternatives, error) {
	source, err := visibleOffer(ctx, q.index, id)
	if err != nil {
		return Alternatives{}, err
	}
	if source.ModelKey == "" {
		return Alternatives{Shops: []AlternativeShop{}}, nil
	}
	selection, err := q.offers.SelectAlternatives(ctx, source.ModelKey, id.Tenant)
	if err != nil {
		return Alternatives{}, errs.New(
			errs.Unavailable,
			"catalog.alternatives_unavailable",
			"другие продавцы недоступны",
		).Wrap(err)
	}
	if len(selection.IDs) == 0 {
		return Alternatives{Shops: []AlternativeShop{}}, nil
	}

	offers, err := q.index.GetMany(ctx, selection.IDs)
	if err != nil {
		return Alternatives{}, err
	}
	return groupAlternatives(source, selection, offers), nil
}

func groupAlternatives(
	source ports.OfferDocument, selection ports.AlternativeSelection, offers []ports.OfferDocument,
) Alternatives {
	result := Alternatives{
		Shops:     make([]AlternativeShop, 0, min(selection.Total, ports.MaxAlternativeShops)),
		Total:     selection.Total,
		Truncated: selection.Truncated || len(offers) < len(selection.IDs),
	}
	byShop := make(map[string][]ports.OfferDocument)
	for _, offer := range offers {
		if !offer.Visible || offer.ModelKey != source.ModelKey || offer.TenantID == source.TenantID {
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
