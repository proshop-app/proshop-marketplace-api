package checkout

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// SelectDelivery запоминает пункт выдачи и расчёты всех продавцов.
func (c *Checkout) SelectDelivery(selection Selection, quotes map[ids.TenantID]delivery.Quote, now time.Time) error {
	if c.state.Status != StatusDraft {
		return ErrNotDraft
	}
	for _, group := range c.state.Groups {
		if !group.Excluded() && (group.Status != "" || group.CreateToken != "" || group.OrderID != "") &&
			(c.state.Delivery == nil || *c.state.Delivery != selection) {
			return ErrSnapshotChanged
		}
		if _, ok := quotes[group.TenantID]; !ok && !group.Excluded() {
			return ErrInvalidQuotes
		}
	}
	for i := range c.state.Groups {
		group := &c.state.Groups[i]
		if group.Abandoned || group.OrderID != "" {
			continue
		}
		if quote, ok := quotes[group.TenantID]; ok {
			if group.Status == GroupDeliveryRequoted {
				if err := c.ApplyDispatchQuote(group.TenantID, quote, now); err != nil {
					return err
				}
			} else {
				group.Quote = &quote
			}
		}
	}
	c.state.Delivery = &selection
	return c.touch(now)
}

// NeedsQuote — продавцы, чей расчёт нужно получить заново: его нет, цена
// доставки устарела или магазин не ответил. Без выбранной доставки — никто.
func (c *Checkout) NeedsQuote(now time.Time) []ids.TenantID {

	var tenants []ids.TenantID

	for _, group := range c.state.Groups {
		if group.Excluded() || group.OrderID != "" {
			continue
		}
		quote := group.Quote

		switch {
		case quote == nil,
			quote.Status == delivery.QuoteAvailable && quote.Expired(now),
			quote.Status == delivery.QuoteUnavailable && quote.Reason == delivery.ReasonSellerUnreachable:
			tenants = append(tenants, group.TenantID)
		}
	}

	return tenants
}

// Requote подменяет расчёты указанных продавцов.
func (c *Checkout) Requote(quotes map[ids.TenantID]delivery.Quote, now time.Time) error {
	if c.state.Status != StatusDraft {
		return ErrNotDraft
	}

	for i := range c.state.Groups {
		if quote, ok := quotes[c.state.Groups[i].TenantID]; ok {
			c.state.Groups[i].Quote = &quote
		}
	}

	return c.touch(now)
}
