package fake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// CreateOrder сохраняет уникальный заказ до возврата ответа приложению.
func (p *Platform) CreateOrder(
	ctx context.Context,
	tenant ids.TenantID,
	request ports.CreateOrderRequest,
) (checkout.SellerOrder, error) {
	if err := p.platformCall(ctx, "create_order"); err != nil {
		return checkout.SellerOrder{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	key := string(tenant) + ":" + request.ExternalCheckoutID + ":" + string(request.GroupID)
	if _, cancelled := p.cancelledOrders[key]; cancelled {
		return checkout.SellerOrder{}, &ports.OrderRefusal{Code: "ORDER_CHECKOUT_CANCELLED"}
	}
	request.Items = append([]ports.OrderItem(nil), request.Items...)
	if err := p.recordOrderRequest(tenant, key, request); err != nil {
		return checkout.SellerOrder{}, err
	}
	if err := p.failing[tenant]; err != nil {
		return checkout.SellerOrder{}, err
	}
	if existing, ok := p.orders[key]; ok {
		return existing, nil
	}
	if !p.orderNow().Before(request.PaymentDueAt) ||
		request.PaymentDueAt.After(p.orderNow().Add(checkout.PaymentWindow+time.Minute)) {
		return checkout.SellerOrder{}, &ports.OrderRefusal{Code: "MARKETPLACE_PAYMENT_DUE_INVALID"}
	}
	if refused, ok := p.orderRefusals[key]; ok {
		return checkout.SellerOrder{}, refused
	}
	if err := p.createErrors[tenant]; err != nil {
		var refusal *ports.OrderRefusal
		if errors.As(err, &refusal) && !refusal.Unexpected && (refusal.Code == "DELIVERY_UNAVAILABLE" ||
			refusal.Code == "DELIVERY_CHANGED" || refusal.Code == "OUT_OF_STOCK") {
			p.orderRefusals[key] = err
		}
		return checkout.SellerOrder{}, err
	}
	if err := p.validateOrderPromo(tenant, key, request.PromoCode); err != nil {
		return checkout.SellerOrder{}, err
	}
	total, err := p.orderTotal(tenant, key, request)
	if err != nil {
		return checkout.SellerOrder{}, err
	}
	if err := p.validateOrderDelivery(tenant, request); err != nil {
		p.orderRefusals[key] = err
		return checkout.SellerOrder{}, err
	}
	order := checkout.SellerOrder{
		Carrier:         delivery.Carrier(request.Carrier),
		PickupPointCode: request.PickupPointCode,
		OrderID:         fmt.Sprintf("order-%d", len(p.orders)+1),
		ExpiresAt:       request.PaymentDueAt.Truncate(time.Millisecond),
		Total:           total,
		Status:          checkout.GroupAwaitingPayment,
	}
	p.orders[key] = order
	p.orderTenants[order.OrderID] = tenant
	if p.AfterCreate != nil {
		p.AfterCreate()
	}
	return order, nil
}

func (p *Platform) recordOrderRequest(tenant ids.TenantID, key string, request ports.CreateOrderRequest) error {
	p.orderRequests[tenant] = append(p.orderRequests[tenant], request)
	identity := request
	identity.PaymentDueAt = time.Time{}
	raw, err := json.Marshal(identity)
	if err != nil {
		return fmt.Errorf("тело заказа для проверки повтора: %w", err)
	}
	if body, ok := p.orderBodies[key]; ok && body != string(raw) {
		return &ports.OrderRefusal{Code: "IDEMPOTENCY_CONFLICT"}
	}
	p.orderBodies[key] = string(raw)
	return nil
}

func (p *Platform) validateOrderPromo(tenant ids.TenantID, key, code string) error {
	if code == "" {
		return nil
	}
	promo, ok := p.promos[tenant]
	if !ok || promo.PromoCode == nil || !promo.PromoCode.Valid {
		refusal := checkout.ErrPromoInvalid
		if promo.PromoCode != nil && promo.PromoCode.Message != nil {
			refusal = refusal.WithMessage(*promo.PromoCode.Message)
		}
		p.orderRefusals[key] = refusal
		return refusal
	}
	return nil
}

func (p *Platform) orderTotal(tenant ids.TenantID, key string, request ports.CreateOrderRequest) (money.Money, error) {
	total := request.DeliveryPrice
	for _, item := range request.Items {
		discounts := item.Discounts
		current := p.promos[tenant]
		if request.PromoCode == "" && current.PromoCode != nil {
			current = ports.GroupPricing{}
		}
		actual := current.Discounts[item.ProductID]
		if !sameDiscounts(discounts, actual) {
			refused := &ports.PriceChanged{
				Items: []checkout.PriceChange{
					{ProductID: item.ProductID, Price: item.Price},
				},
			}
			p.orderRefusals[key] = refused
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
		if current, ok := p.items[tenant][item.ProductID]; ok && current.Price != item.Price {
			refused := &ports.PriceChanged{
				Items: []checkout.PriceChange{
					{ProductID: item.ProductID, Price: current.Price},
				},
			}
			p.orderRefusals[key] = refused
			return money.Money{}, refused
		}
	}
	return total, nil
}

// GetOrder отдаёт заданный тестом статус заказа этого магазина.
func (p *Platform) GetOrder(ctx context.Context, tenant ids.TenantID, id string) (checkout.SellerOrder, error) {
	if err := p.platformCall(ctx, "get_order"); err != nil {
		return checkout.SellerOrder{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pollCalls[tenant]++
	if err := p.pollErrors[tenant]; err != nil {
		return checkout.SellerOrder{}, err
	}
	if err := p.failing[tenant]; err != nil {
		return checkout.SellerOrder{}, err
	}
	for _, order := range p.orders {
		if order.OrderID == id && p.orderTenants[id] == tenant {
			return order, nil
		}
	}
	return checkout.SellerOrder{}, checkout.ErrNotFound
}

// SetOrderStatus моделирует оплату и исполнение на стороне магазина.
func (p *Platform) SetOrderStatus(id string, status checkout.GroupStatus, reason string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for key, order := range p.orders {
		if order.OrderID != id {
			continue
		}
		order.Status, order.Reason = status, reason
		order.Revision++
		p.orders[key] = order
	}
}

// OrderStatuses отдаёт статусы известных магазину заказов и считает запросы сверки.
func (p *Platform) OrderStatuses(
	ctx context.Context,
	tenant ids.TenantID,
	orderIDs []string,
) ([]checkout.OrderStatus, error) {
	if err := p.platformCall(ctx, "order_statuses"); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.statusCalls[tenant] = append(p.statusCalls[tenant], len(orderIDs))
	if err := p.failing[tenant]; err != nil {
		return nil, err
	}
	if p.statusFailures[tenant] > 0 {
		p.statusFailures[tenant]--
		return nil, ports.ErrPlatformTimeout.Wrap(context.DeadlineExceeded)
	}
	var statuses []checkout.OrderStatus
	for _, order := range p.orders {
		if p.orderTenants[order.OrderID] == tenant && slices.Contains(orderIDs, order.OrderID) {
			statuses = append(statuses, checkout.OrderStatus{
				PaymentHeldUntil: order.PaymentHeldUntil,
				OrderID:          order.OrderID,
				Number:           order.Number,
				Steps:            order.Steps,
				ReturnRequest:    order.ReturnRequest,
				Status:           order.Status,
				Reason:           order.Reason,
				Tracking:         order.Tracking,
				Revision:         order.Revision,
			})
		}
	}
	return statuses, nil
}

// StatusCalls — размеры пачек сверки по магазину, в порядке запросов.
func (p *Platform) StatusCalls(tenant ids.TenantID) []int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]int(nil), p.statusCalls[tenant]...)
}

// OrderCount считает созданные заказы для проверки идемпотентности.
func (p *Platform) OrderCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.orders)
}

// SetOrderTotal позволяет проверить отказ при неверной сумме ответа сервера.
func (p *Platform) SetOrderTotal(id string, total money.Money) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for key, order := range p.orders {
		if order.OrderID == id {
			order.Total = total
			p.orders[key] = order
		}
	}
}

// FailCreate моделирует отказ создания независимо от проверки настроек и расчёта.
func (p *Platform) FailCreate(tenant ids.TenantID, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.createErrors[tenant] = err
}

// FailPoll моделирует отказ опроса уже созданного заказа.
func (p *Platform) FailPoll(tenant ids.TenantID, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pollErrors[tenant] = err
}

// PollCalls — обращения к магазину, включая неудачные.
func (p *Platform) PollCalls(tenant ids.TenantID) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pollCalls[tenant]
}

// OrderRequests возвращает копии тел всех попыток создания для проверки неизменности.
func (p *Platform) OrderRequests(tenant ids.TenantID) []ports.CreateOrderRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	result := append([]ports.CreateOrderRequest(nil), p.orderRequests[tenant]...)
	for i := range result {
		result[i].Items = append([]ports.OrderItem(nil), result[i].Items...)
	}
	return result
}

func (p *Platform) validateOrderDelivery(tenant ids.TenantID, request ports.CreateOrderRequest) error {
	_, hasSettings := p.settings[tenant]
	offered, hasQuote := p.quotes[tenant]
	if !hasSettings || !hasQuote {
		return nil
	}
	if !offered.Available {
		return &ports.OrderRefusal{Code: "DELIVERY_UNAVAILABLE"}
	}
	if request.DeliveryPrice != (money.Money{}) {
		return &ports.OrderRefusal{Code: "DELIVERY_CHANGED"}
	}
	return nil
}

// SetTracking — задаёт отслеживание заказа для сценария.
func (p *Platform) SetTracking(id string, tracking *checkout.Tracking) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for key, order := range p.orders {
		if order.OrderID == id {
			order.Tracking = tracking
			p.orders[key] = order
		}
	}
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

// StubPayment моделирует идемпотентное подтверждение серверного заказа.
func (p *Platform) StubPayment(ctx context.Context, tenant ids.TenantID, id string, amount money.Money) error {
	if err := p.platformCall(ctx, "stub_payment"); err != nil {
		return err
	}
	p.mu.Lock()
	var after func()
	defer func() {
		p.mu.Unlock()
		if after != nil {
			after()
		}
	}()
	p.stubCalls = append(p.stubCalls, tenant)
	if err := p.failing[tenant]; err != nil {
		return err
	}
	for key, order := range p.orders {
		if order.OrderID != id || p.orderTenants[id] != tenant {
			continue
		}
		if order.Total != amount {
			return &ports.OrderRefusal{Code: "MARKETPLACE_STUB_PAYMENT_AMOUNT"}
		}
		if p.stubPaid[key] && (order.Status == checkout.GroupPaid ||
			order.Status == checkout.GroupShipped || order.Status == checkout.GroupDelivered) {
			return nil
		}
		if order.Status != checkout.GroupAwaitingPayment {
			return &ports.OrderRefusal{Code: "MARKETPLACE_STUB_PAYMENT_STATE"}
		}
		deadline := order.ExpiresAt
		if !order.PaymentHeldUntil.IsZero() {
			deadline = order.PaymentHeldUntil
		}
		if !p.orderNow().Before(deadline) {
			return &ports.OrderRefusal{Code: "ORDER_PAYMENT_EXPIRED"}
		}
		p.stubPaid[key] = true
		order.Status = checkout.GroupPaid
		p.orders[key] = order
		after = p.AfterStubPayment
		return nil
	}
	return &ports.OrderRefusal{Code: "ORDER_NOT_FOUND"}
}

// StubPaymentCalls возвращает все попытки, включая неуспешные.
func (p *Platform) StubPaymentCalls() []ids.TenantID {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]ids.TenantID(nil), p.stubCalls...)
}
