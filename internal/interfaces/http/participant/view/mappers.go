package view

import (
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// ShopCard переводит карточку магазина в публичный ответ.
func ShopCard(card ports.ShopCard) ShopCardJSON {
	return ShopCardJSON{ShopCard: card, FromPrice: httpkit.RublesPointer(card.FromPrice)}
}

// ShopCards переводит карточки магазинов в публичный ответ.
func ShopCards(cards []ports.ShopCard) []ShopCardJSON {
	result := make([]ShopCardJSON, 0, len(cards))
	for _, card := range cards {
		result = append(result, ShopCard(card))
	}
	return result
}
