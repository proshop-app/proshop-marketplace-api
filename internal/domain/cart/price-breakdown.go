package cart

import (
	"math/big"

	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// PriceBreakdown использует только согласованный снимок магазина, без цен каталога.
func PriceBreakdown(price money.Money, quantity int, amount money.Money) (money.Money, money.Money, int, error) {
	base, err := price.MulRatio(int64(quantity), 1)
	if err != nil {
		return money.Money{}, money.Money{}, 0, err
	}
	discount, err := base.Sub(amount)
	if err != nil {
		return money.Money{}, money.Money{}, 0, money.ErrInvalid.Wrap(err)
	}
	if discount.IsNegative() || amount.IsNegative() {
		return money.Money{}, money.Money{}, 0, money.ErrInvalid
	}
	percent := 0
	if !base.IsZero() {
		numerator := new(big.Int).Mul(big.NewInt(discount.Kopecks()), big.NewInt(200))
		numerator.Add(numerator, big.NewInt(base.Kopecks()))
		denominator := new(big.Int).Mul(big.NewInt(base.Kopecks()), big.NewInt(2))
		percent = int(numerator.Quo(numerator, denominator).Int64())
	}
	return base, discount, percent, nil
}
