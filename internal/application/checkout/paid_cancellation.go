package checkout

import (
	"context"
	"errors"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

var errPaidCancellationRefused = errs.New(
	errs.Invalid,
	checkout.ErrOrderNotCancellable.Key(),
	checkout.ErrOrderNotCancellable.Message(),
)

func (s *Service) enqueuePaidCancellation(ctx context.Context, request orderTask, tenant ids.TenantID) error {
	now := s.clock.Now()
	// Синхронный ответ остаётся частью договора. Задача страхует обрыв запроса или процесса.
	pending := ports.NewTask{
		Kind:        TaskCancelOrder,
		TenantID:    tenant,
		DedupKey:    TaskCancelOrder + ":paid:" + string(tenant) + ":" + request.PaidOrderID,
		At:          now,
		AvailableAt: now.Add(s.orderCallBudget() + completionTimeout),
	}
	task, err := withOrderTaskPayload(pending, request)
	if err != nil {
		return err
	}
	return s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return tx.Outbox().Enqueue(ctx, task)
	})
}

func (s *Service) retryPaidCancellation(ctx context.Context, request orderTask, tenant ids.TenantID) error {
	current, err := readCheckoutForPaidCancellation(ctx, s, request)
	if err != nil {
		return err
	}
	group, err := buyerActionGroup(current, tenant)
	if err != nil {
		return err
	}
	if group.OrderID != request.PaidOrderID {
		return errPaidCancellationRefused
	}
	needed, err := group.CancellationByBuyer()
	if err != nil {
		return errPaidCancellationRefused.Wrap(err)
	}
	if !needed {
		return nil
	}
	order, err := s.cancelPaidAtShop(ctx, tenant, group.OrderID)
	if err != nil {
		if errors.Is(err, checkout.ErrOrderNotCancellable) {
			return errPaidCancellationRefused.Wrap(err)
		}
		return actionFailure(err, request.CheckoutID, tenant)
	}
	_, err = s.saveBuyerOrder(ctx, request.BuyerID, request.CheckoutID, tenant, order)
	return err
}

func readCheckoutForPaidCancellation(
	ctx context.Context,
	reader ports.CheckoutBuyerReader,
	request orderTask,
) (*checkout.Checkout, error) {
	for {
		current, err := reader.LoadForBuyer(ctx, request.BuyerID, request.CheckoutID)
		if !errors.Is(err, checkout.ErrConflict) {
			return current, err
		}

		// UnitOfWork присоединяет ошибку отката. Такой сбой должен обработать исполнитель задачи.
		var joined interface{ Unwrap() []error }
		if errors.As(err, &joined) {
			return nil, err
		}
		// Повторяем только чтение после отката. Команда магазину ещё не отправлена.
		if err := waitUpdate(ctx); err != nil {
			return nil, err
		}
	}
}

func (s *Service) cancelPaidAtShop(
	ctx context.Context,
	tenant ids.TenantID,
	orderID string,
) (checkout.SellerOrder, error) {
	order, err := s.platform.CancelPaidOrder(ctx, tenant, orderID)
	if err != nil {
		return checkout.SellerOrder{}, err
	}
	if order.OrderID != orderID || order.Status != checkout.GroupReturned ||
		order.Reason != checkout.CancelledBeforeShipment {
		return checkout.SellerOrder{}, checkout.ErrInvalidOrder
	}
	return order, nil
}
