package ports

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// CartVerifier перепроверяет корзину после изменения условий магазина.
type CartVerifier interface {
	Verify(context.Context, ids.UUID) (cart.State, error)
}

// GroupPriceReader читает цену и скидки одной группы магазина.
type GroupPriceReader interface {
	PriceGroup(context.Context, ids.TenantID, GroupPricingRequest) (GroupPricing, error)
}
