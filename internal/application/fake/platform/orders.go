// Package platform содержит операции тестового шлюза сервера установки.
package platform

import (
	"slices"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// OrderTotal сверяет скидки и цены и рассчитывает сумму заказа с доставкой.
func OrderTotal(
	request ports.CreateOrderRequest,
	pricing ports.GroupPricing,
	items map[ids.ProductID]ports.ItemCheck,
) (money.Money, error) {
	total := request.DeliveryPrice
	if request.PromoCode == "" && pricing.PromoCode != nil {
		pricing = ports.GroupPricing{}
	}
	for _, item := range request.Items {
		actual := pricing.Discounts[item.ProductID]
		if !sameDiscounts(item.Discounts, actual) {
			refused := &ports.PriceChanged{
				Items: []checkout.PriceChange{
					{ProductID: item.ProductID, Price: item.Price},
				},
			}
			return money.Money{}, refused
		}
		amount, err := cart.DiscountedAmount(item.Price, item.Quantity, actual)
		if err != nil {
			return money.Money{}, err
		}
		total, err = total.Add(amount)
		if err != nil {
			return money.Money{}, err
		}
		if current, ok := items[item.ProductID]; ok && current.Price != item.Price {
			refused := &ports.PriceChanged{
				Items: []checkout.PriceChange{
					{ProductID: item.ProductID, Price: current.Price},
				},
			}
			return money.Money{}, refused
		}
	}
	return total, nil
}

// Сервер сравнивает набор скидок независимо от их порядка в запросе.
func sameDiscounts(expected, actual []cart.Discount) bool {
	if len(expected) != len(actual) {
		return false
	}
	for _, discount := range expected {
		if !slices.Contains(actual, discount) {
			return false
		}
	}
	return true
}
