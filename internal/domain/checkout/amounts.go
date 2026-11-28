package checkout

import (
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func (c *Checkout) recount() error {
	goodsTotal, deliveryTotal := money.Money{}, money.Money{}

	for i := range c.state.Groups {
		group := &c.state.Groups[i]
		goods := money.Money{}

		for _, line := range group.Lines {
			amount, err := cart.DiscountedAmount(line.Price, line.Quantity, line.Discounts)
			if err != nil {
				return err
			}

			if goods, err = goods.Add(amount); err != nil {
				return err
			}
		}

		group.Goods = goods
		group.DeliveryPrice = money.Money{}

		var err error
		if group.Excluded() {
			continue
		}
		if goodsTotal, err = goodsTotal.Add(goods); err != nil {
			return err
		}

		if group.Quote != nil && group.Quote.Status == delivery.QuoteAvailable {
			group.DeliveryPrice = money.Money{}
			if deliveryTotal, err = deliveryTotal.Add(group.DeliveryPrice); err != nil {
				return err
			}
		}
	}

	total, err := goodsTotal.Add(deliveryTotal)
	if err != nil {
		return err
	}

	c.state.GoodsTotal, c.state.DeliveryTotal, c.state.Total = goodsTotal, deliveryTotal, total

	return nil
}
