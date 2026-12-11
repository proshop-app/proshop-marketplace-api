package moneyrefund

import (
	"context"
	"errors"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/application/taskexecutor"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Project отправляет сохранённое состояние операции продавцу.
func (s *Service) Project(ctx context.Context, task ports.Task) (taskexecutor.Completion, error) {
	id, err := refundTaskID(task.Payload)
	if err != nil {
		return nil, moneyrefund.ErrBasis.Wrap(err)
	}
	work, err := s.reader.Projection(ctx, id)
	if errors.Is(err, moneyrefund.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if work.Address.TenantID != task.TenantID || work.Delivery != moneyrefund.Pending {
		return nil, nil
	}
	version := work.Value.Refund.MoneyRefund.Version
	err = s.seller.PutMoneyRefundProjection(ctx, work.Address, work.Value)
	if err == nil {
		return s.completeDelivery(task, id, version, "applied"), nil
	}
	switch errs.CodeOf(err) {
	case errs.Invalid, errs.Conflict, errs.NotFound:
		return s.completeDelivery(task, id, version, "review"), nil
	}
	return nil, err
}

func (s *Service) completeDelivery(
	task ports.Task, id ids.UUID, version int64, state string,
) taskexecutor.Completion {
	return func(ctx context.Context) error {
		return s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
			return tx.MoneyRefunds().CompleteDelivery(ctx, task, id, version, state)
		})
	}
}
