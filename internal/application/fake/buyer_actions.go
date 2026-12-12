package fake

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake/platform"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// ActionCalls — сколько команд покупателя дошло до магазина.
func (p *Platform) ActionCalls(tenant ids.TenantID) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.actionCalls[tenant]
}

// CancelPaidOrder моделирует отмену до передачи перевозчику, повтор отвечает тем же.
func (p *Platform) CancelPaidOrder(
	ctx context.Context,
	tenant ids.TenantID,
	id string,
) (checkout.SellerOrder, error) {
	if err := p.platformCall(ctx, "cancel_paid_order"); err != nil {
		return checkout.SellerOrder{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.actionCalls[tenant]++
	if err := p.failing[tenant]; err != nil {
		return checkout.SellerOrder{}, err
	}
	for key, order := range p.orders {
		if order.OrderID != id || p.orderTenants[id] != tenant {
			continue
		}
		if err := platform.CancelPaid(&order); err != nil {
			return checkout.SellerOrder{}, err
		}
		p.orders[key] = order
		return order, nil
	}
	return checkout.SellerOrder{}, checkout.ErrNotFound
}
