package catalog

import (
	"context"
	"fmt"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
)

// Назначенные в этой пачке номера видны следующим карточкам до записи в базу.
func assignItems(ctx context.Context, store ports.CatalogItemLinks, inputs []catalog.ItemInput) error {
	if len(inputs) == 0 {
		return nil
	}
	matches, err := store.Candidates(ctx, inputs)
	if err != nil {
		return err
	}
	if len(inputs) != len(matches) {
		return fmt.Errorf("неполный ответ кандидатов товара")
	}
	keys := map[string]catalog.ItemCandidate{}
	codes := map[string]catalog.ItemCandidate{}
	links := make([]ports.ItemLink, 0, len(inputs))
	for i, input := range inputs {
		match := matches[i]
		candidates := match.Candidates
		if input.Content.Brand != nil {
			input.Content.Brand.ID = match.BrandID
		}
		if candidates.Exact.ID == 0 {
			candidates.Exact = keys[input.MatchKey]
		}
		for _, code := range input.Content.Barcodes {
			if candidate, ok := codes[code]; ok {
				candidates.Barcodes = append(candidates.Barcodes, candidate)
			}
		}
		decision := catalog.AssignItem(input, candidates)
		create := decision.ID == 0 && decision.Source == catalog.ItemCreated
		if create {
			decision.ID = match.NewID
			candidate := catalog.ItemCandidate{ID: match.NewID, BrandKey: input.BrandKey}
			if decision.MatchKey != "" {
				keys[decision.MatchKey] = candidate
			}
			for _, code := range decision.Barcodes {
				candidate.Barcode = code
				codes[code] = candidate
			}
		}
		links = append(links, ports.ItemLink{Input: input, Decision: decision, Create: create})
	}
	return store.SaveLinks(ctx, links)
}
