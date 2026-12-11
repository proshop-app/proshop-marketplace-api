package moneyrefund

import (
	"context"
	"errors"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/application/taskexecutor"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

// projectionFailure оставляет классы повтора доступными исполнителю, журналу передаёт только класс ошибки.
type projectionFailure struct {
	cause error
}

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
	err = s.seller.PutMoneyRefundProjection(ctx, work.Address, work.Value)
	outcome, state := projectionOutcome(err)
	s.observer.RecordRefundCall(ctx, ports.RefundCall{
		TenantID:   task.TenantID,
		RefundID:   id,
		Attempt:    task.Attempts,
		Channel:    ports.RefundCallProjection,
		Outcome:    outcome,
		ErrorClass: callErrorClass(err),
	})
	delivery := ports.RefundDelivery{
		RefundID: id,
		Version:  work.Value.Refund.MoneyRefund.Version,
		State:    state,
	}
	if err != nil {
		delivery.Error = callErrorText(err)
		if state == "" {
			return s.saveDelivery(delivery), projectionFailure{cause: err}
		}
	}
	return s.saveDelivery(delivery), nil
}

func projectionOutcome(err error) (string, string) {
	if err == nil {
		return ports.RefundCallSucceeded, "applied"
	}
	switch errs.CodeOf(err) {
	case errs.Conflict:
		return ports.RefundCallConflict, "review"
	case errs.Invalid, errs.NotFound:
		return ports.RefundCallFailed, "review"
	case errs.Unauthorized, errs.Forbidden:
		return ports.RefundCallFailed, ""
	default:
		return ports.RefundCallUnknown, ""
	}
}

func (e projectionFailure) Error() string {
	return callErrorClass(e.cause)
}

func (e projectionFailure) Unwrap() error {
	return e.cause
}

func (s *Service) saveDelivery(delivery ports.RefundDelivery) taskexecutor.Completion {
	return func(ctx context.Context, resolution ports.TaskResolution) error {
		return s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
			return tx.MoneyRefunds().SaveDelivery(ctx, delivery, resolution)
		})
	}
}
