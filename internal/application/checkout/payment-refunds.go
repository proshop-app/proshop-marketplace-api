package checkout

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func captureRefundShares(orders map[ids.TenantID]string) func(context.Context, ports.Tx, *checkout.Checkout) error {
	return func(ctx context.Context, tx ports.Tx, current *checkout.Checkout) error {
		shares := make([]moneyrefund.Payment, 0, len(orders))
		purchase := current.ID()
		for _, group := range current.Groups() {
			if group.OrderID == "" || orders[group.TenantID] != group.OrderID {
				continue
			}
			share, err := refundShare(purchase, group)
			if err != nil {
				return err
			}
			shares = append(shares, share)
		}
		return tx.MoneyRefunds().Capture(ctx, purchase, shares)
	}
}

func refundShare(id ids.UUID, group checkout.Group) (moneyrefund.Payment, error) {
	amount, err := group.Goods.Add(group.DeliveryPrice)
	if err != nil {
		return moneyrefund.Payment{}, err
	}
	share := moneyrefund.Payment{
		Address: moneyrefund.Address{
			PurchaseID:         id,
			TenantID:           group.TenantID,
			GroupID:            string(group.TenantID),
			OrderID:            group.OrderID,
			ExternalCheckoutID: group.ExternalCheckoutID,
		},
		Amount:   amount,
		Outbound: group.DeliveryPrice,
		Lines:    make([]moneyrefund.PaidLine, 0, len(group.Lines)),
	}
	var goods money.Money
	for _, line := range group.Lines {
		paid, err := cart.DiscountedAmount(line.Price, line.Quantity, line.Discounts)
		if err != nil {
			return moneyrefund.Payment{}, err
		}
		goods, err = goods.Add(paid)
		if err != nil {
			return moneyrefund.Payment{}, err
		}
		share.Lines = append(share.Lines, moneyrefund.PaidLine{
			ItemID:   line.Offer.Product,
			Quantity: line.Quantity,
			Paid:     paid,
		})
	}
	if goods != group.Goods || group.DeliveryPrice.IsNegative() {
		return moneyrefund.Payment{}, moneyrefund.ErrBasis
	}
	return share, nil
}
