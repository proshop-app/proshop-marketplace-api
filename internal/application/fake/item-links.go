package fake

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
)

type itemLinks struct{ d *data }

// EmptyItemCatalog представляет пустой каталог в тестах перестройки.
type EmptyItemCatalog struct{}

func (t *tx) CatalogItemLinks() ports.CatalogItemLinks { return itemLinks{t.data} }

func (r itemLinks) Candidates(_ context.Context, inputs []catalog.ItemInput) ([]ports.ItemMatch, error) {
	matches := make([]ports.ItemMatch, len(inputs))
	for i, input := range inputs {
		c := r.d.itemLinks[input.Offer]
		c.Exact = r.d.itemKeys[input.MatchKey]
		c.Requested = r.d.itemRecords[int64(input.Selection)]
		for _, code := range input.Content.Barcodes {
			if candidate, ok := r.d.itemCodes[code]; ok {
				c.Barcodes = append(c.Barcodes, candidate)
			}
		}
		r.d.nextItem++
		matches[i] = ports.ItemMatch{Candidates: c, NewID: r.d.nextItem}
	}
	return matches, nil
}

func (r itemLinks) SaveLinks(_ context.Context, links []ports.ItemLink) error {
	for _, link := range links {
		d := link.Decision
		if link.Create {
			c := catalog.ItemCandidate{ID: d.ID, BrandKey: link.Input.BrandKey}
			r.d.itemRecords[d.ID] = c
			if d.MatchKey != "" {
				r.d.itemKeys[d.MatchKey] = c
			}
			for _, code := range d.Barcodes {
				c.Barcode = code
				r.d.itemCodes[code] = c
			}
		}
		r.d.itemLinks[link.Input.Offer] = catalog.ItemCandidates{Current: d.ID, Source: d.Source}
	}
	return nil
}

// EmptyItemCatalog представляет пустой каталог при проверке индексации предложений.

// RebuildItems наполняет строящееся поколение в порядке номеров.
func (EmptyItemCatalog) RebuildItems(context.Context, string) error { return nil }

func (r itemLinks) ClaimUnassigned(_ context.Context, limit int) ([]catalog.ProductState, error) {
	var states []catalog.ProductState
	for _, p := range r.d.products {
		link := r.d.itemLinks[ids.OfferID{Tenant: p.TenantID, Product: p.ProductID}]
		if !p.Deleted && !link.Blocked && link.Current == 0 {
			states = append(states, p)
		}
		if len(states) == limit {
			break
		}
	}
	return states, nil
}
