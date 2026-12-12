package fake

import (
	"context"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type checkoutRefundPayments struct {
	ports.MoneyRefundStore
}

func (t *tx) MoneyRefunds() ports.MoneyRefundStore { return checkoutRefundPayments{} }

func (checkoutRefundPayments) Capture(context.Context, ids.UUID, []moneyrefund.Payment) error {
	return nil
}

func (checkoutRefundPayments) Confirm(context.Context, ids.UUID, map[ids.TenantID]string, time.Time) error {
	return nil
}
