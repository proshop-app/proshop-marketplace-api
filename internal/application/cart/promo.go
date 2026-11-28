package cart

import (
	"context"
	"strings"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// SetPromo сохраняет код группы или удаляет его при пустом значении.
func (s *Service) SetPromo(ctx context.Context, buyer ids.UUID, tenant ids.TenantID, code string) (cart.State, error) {
	removing := strings.TrimSpace(code) == ""
	promo := func(c *cart.Cart, now time.Time) (bool, error) {
		return c.SetPromo(tenant, code, now, s.ttl)
	}
	return s.change(ctx, cartChange{buyer: buyer, tenant: tenant, removing: removing, mutate: promo})
}

func pricingChecks(tenant ids.TenantID, result ports.GroupPricing) []cart.Check {
	checks := make([]cart.Check, 0, len(result.Items))
	for _, item := range result.Items {
		checks = append(checks, cart.Check{
			Offer:     ids.OfferID{Tenant: tenant, Product: item.ProductID},
			Exists:    item.Exists,
			Price:     item.Price,
			Available: item.Available,
		})
	}
	return checks
}
