package storecache

import (
	"encoding/json"
	"slices"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

var errCorruptCardCache = errs.New(errs.CorruptData, "storecache.corrupt", "некорректная запись кэша карточек")

func decodeCards[T any](raw []byte, valid func(T) bool) (T, error) {
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		return value, errCorruptCardCache.Wrap(err)
	}
	if !valid(value) {
		return value, errCorruptCardCache
	}
	return value, nil
}

func validCards(items []ports.ShopCard) bool {
	for _, card := range items {
		if card.TenantID == "" || card.Slug == "" || card.Name == "" || card.Products == nil ||
			len(card.Products) > 3 {
			return false
		}
	}
	return true
}

func clonePage(page ports.ShopPage) ports.ShopPage {
	page.Items = cloneCards(page.Items)
	return page
}

func cloneCards(items []ports.ShopCard) []ports.ShopCard {
	cloned := slices.Clone(items)
	for i := range cloned {
		card := &cloned[i]
		card.Logo = clonePointer(card.Logo)
		card.Mark = clonePointer(card.Mark)
		card.Category = clonePointer(card.Category)
		card.FromPrice = clonePointer(card.FromPrice)
		card.Rating = clonePointer(card.Rating)
		card.Products = slices.Clone(card.Products)
		for j := range card.Products {
			card.Products[j].Image = clonePointer(card.Products[j].Image)
		}
	}
	return cloned
}

func clonePointer[T any](pointer *T) *T {
	if pointer == nil {
		return nil
	}
	value := *pointer
	return &value
}
