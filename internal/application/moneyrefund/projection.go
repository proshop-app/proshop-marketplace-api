package moneyrefund

import (
	"context"
	"errors"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Project отправляет сохранённое состояние операции продавцу.
func (s *Service) Project(ctx context.Context, task ports.Task) error {
	id, err := refundTaskID(task.Payload)
	if err != nil {
		return moneyrefund.ErrBasis.Wrap(err)
	}
	work, err := s.reader.Projection(ctx, id)
	if errors.Is(err, moneyrefund.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if work.Address.TenantID != task.TenantID || work.Delivery != moneyrefund.Pending {
		return nil
	}
	version := work.Value.Refund.MoneyRefund.Version
	err = s.seller.PutMoneyRefundProjection(ctx, work.Address, work.Value)
	if err == nil {
		return s.markDelivery(ctx, id, version, "applied")
	}
	switch errs.CodeOf(err) {
	case errs.Invalid, errs.Conflict, errs.NotFound:
		return s.markDelivery(ctx, id, version, "review")
	}
	return err
}

func (s *Service) markDelivery(ctx context.Context, id ids.UUID, version int64, state string) error {
	return s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return tx.MoneyRefunds().MarkDelivery(ctx, id, version, state)
	})
}
