// Package catalog содержит операции над тестовым снимком поискового индекса.
package catalog

import (
	"sort"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

// SelectOffers выбирает самое дешёвое совпадение в каждой плитке и кандидатов для фасетов.
func SelectOffers(
	documents map[string]ports.OfferDocument,
	matches func(ports.OfferDocument) bool,
) (hits, candidates []ports.OfferDocument) {
	for _, doc := range documents {
		if doc.AddressOnly {
			continue
		}
		members := []ports.OfferDocument{doc}
		if doc.Tile != nil {
			members = doc.Tile.Members
		}
		var matched []ports.OfferDocument
		for _, member := range members {
			if member.TileKey != "" {
				member.Listed = true
			}
			if matches(member) {
				matched = append(matched, member)
			}
		}
		if len(members) > 0 {
			candidates = append(candidates, members[0])
		}
		if len(matched) > 0 {
			sort.SliceStable(matched, func(i, j int) bool { return matched[i].Price < matched[j].Price })
			hits = append(hits, matched[0])
		}
	}

	return hits, candidates
}

// OfferPage сортирует найденные предложения и возвращает запрошенную страницу.
func OfferPage(hits []ports.OfferDocument, query ports.OfferQuery, facets []ports.Facet) ports.OfferPage {
	sortOffers(hits, query.Sort)
	page := ports.OfferPage{Facets: facets, Total: len(hits), TotalRelation: "eq"}
	for i := query.Offset; i < len(hits) && len(page.Items) < query.Limit; i++ {
		page.Items = append(page.Items, hits[i])
	}

	return page
}

func sortOffers(hits []ports.OfferDocument, order ports.OfferSort) {
	sort.Slice(hits, func(i, j int) bool {
		switch order {
		case ports.SortPriceAsc:
			if hits[i].Price != hits[j].Price {
				return hits[i].Price < hits[j].Price
			}
		case ports.SortPriceDesc:
			if hits[i].Price != hits[j].Price {
				return hits[i].Price > hits[j].Price
			}
		case ports.SortRating:
			a, b := hits[i].Rating, hits[j].Rating
			if (a == nil) != (b == nil) {
				return a != nil
			}
			if a != nil && b != nil && a.Value != b.Value {
				return a.Value > b.Value
			}
			if a != nil && b != nil && a.Count != b.Count {
				return a.Count > b.Count
			}
		case ports.SortNewest:
			if !hits[i].UpdatedAt.Equal(hits[j].UpdatedAt) {
				return hits[i].UpdatedAt.After(hits[j].UpdatedAt)
			}
		}

		return hits[i].ID < hits[j].ID
	})
}
