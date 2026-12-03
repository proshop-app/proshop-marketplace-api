package checkout_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type deniedActions struct{}

func TestBuyerActionsReturnCurrentPaymentViewIncludingRepeat(t *testing.T) {
	for _, action := range []string{"cancel", "return"} {
		t.Run(action, func(t *testing.T) {
			e := setup(t)
			ctx := context.Background()
			purchase := confirmedPurchase(t, e)
			created, err := beginAndExecute(ctx, e, buyerID, purchase.ID, orderContact)
			if err != nil {
				t.Fatal(err)
			}
			first, second := created.Groups[0], created.Groups[1]
			e.store.SeedVerdict(moderation.VerdictState{
				TenantID:  second.TenantID,
				ProductID: "p1",
				Status:    moderation.Pending,
			})
			if err := e.service.ConfirmPayment(ctx, buyerID, purchase.ID); err != nil {
				t.Fatal(err)
			}
			command := func() (checkout.State, error) {
				return e.service.CancelPaidOrder(ctx, buyerID, purchase.ID, first.TenantID)
			}
			if action == "return" {
				e.platform.SetOrderStatus(first.OrderID, checkout.GroupDelivered, "")
				if err := announceOrder(ctx, e, first.TenantID, purchase.ID, first.OrderID); err != nil {
					t.Fatal(err)
				}
				command = func() (checkout.State, error) {
					return e.service.RequestReturn(ctx, buyerID, purchase.ID, first.TenantID, checkout.ReturnDefective)
				}
			}

			for _, hold := range []string{checkout.HoldModerationPending, checkout.HoldPaymentExpired} {
				view, err := command()
				if err != nil {
					t.Fatal(err)
				}
				current, err := e.service.Get(ctx, buyerID, purchase.ID)
				if err != nil || current.Groups[1].PaymentHold != hold || !reflect.DeepEqual(view, current) {
					t.Fatalf(
						"ожидался снимок GET с paymentHold=%s, получено %q, ошибка GET=%v",
						hold,
						view.Groups[1].PaymentHold,
						err,
					)
				}
				e.clock.Advance(checkout.PaymentWindow)
			}
			if e.platform.ActionCalls(first.TenantID) != 1 {
				t.Fatal("повтор не должен отправлять команду магазину")
			}
		})
	}
}

func TestBuyerCancelsOneShopOrderAndRepeatDoesNotCallShop(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	state := paidPurchase(t, e)
	first := state.Groups[0]

	cancelled, err := e.service.CancelPaidOrder(ctx, buyerID, state.ID, first.TenantID)
	if err != nil || cancelled.Groups[0].Status != checkout.GroupReturned ||
		cancelled.Groups[0].Reason != checkout.CancelledBeforeShipment {
		t.Fatalf("отмена заказа магазина: %+v %v", cancelled.Groups[0], err)
	}
	if cancelled.Groups[1].Status != checkout.GroupPaid || cancelled.Status != checkout.StatusPaid {
		t.Fatalf("остальные заказы и оплата покупки сохраняются: %+v", cancelled)
	}
	again, err := e.service.CancelPaidOrder(ctx, buyerID, state.ID, first.TenantID)
	if err != nil || again.Version != cancelled.Version || e.platform.ActionCalls(first.TenantID) != 1 {
		t.Fatal("повтор состоявшейся отмены не тревожит магазин", err)
	}
}

func TestBuyerCannotCancelShippedOrForeignOrder(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	state := paidPurchase(t, e)
	first := state.Groups[0]
	stranger := ids.UUID("11111111-1111-4111-8111-111111111111")
	if _, err := e.service.CancelPaidOrder(ctx, stranger, state.ID, first.TenantID); !errors.Is(
		err,
		checkout.ErrNotFound,
	) {
		t.Fatal("чужую покупку не отменить", err)
	}
	// Магазин уже отдал заказ, событие до площадки ещё не дошло: решает магазин.
	e.platform.SetOrderStatus(first.OrderID, checkout.GroupShipped, "")
	_, err := e.service.CancelPaidOrder(ctx, buyerID, state.ID, first.TenantID)
	if !errors.Is(err, checkout.ErrOrderNotCancellable) {
		t.Fatal("уехавший заказ не отменяется", err)
	}
	if err := announceOrder(ctx, e, first.TenantID, state.ID, first.OrderID); err != nil {
		t.Fatal(err)
	}
	calls := e.platform.ActionCalls(first.TenantID)
	_, err = e.service.CancelPaidOrder(ctx, buyerID, state.ID, first.TenantID)
	if !errors.Is(err, checkout.ErrOrderNotCancellable) || e.platform.ActionCalls(first.TenantID) != calls {
		t.Fatal("известный уехавшим заказ отклоняется без запроса магазину", err)
	}
}

func TestBuyerCancellationKeepsStateWhenShopIsDown(t *testing.T) {
	e := setup(t)
	state := paidPurchase(t, e)
	first := state.Groups[0]
	down := errors.New("нет связи")
	e.platform.Fail(first.TenantID, down)
	_, err := e.service.CancelPaidOrder(context.Background(), buyerID, state.ID, first.TenantID)
	if !errors.Is(err, checkout.ErrOrderActionUnavailable) || !errors.Is(err, down) {
		t.Fatal("покупателю — общий отказ, причина — в журнал", err)
	}
	if typed, ok := errs.As(err); !ok || strings.Contains(typed.Message(), down.Error()) {
		t.Fatal("ответ сервера магазина не показывается покупателю", err)
	}
	if groupStatuses(t, e, state.ID)[0] != checkout.GroupPaid {
		t.Fatal("без ответа магазина отмена не обещается")
	}

	ctx := context.Background()
	executor := appcheckout.NewExecutor(e.store, e.clock, e.service, nil, 3)
	e.clock.Advance(time.Minute)
	claimed, _, err := executor.Refill(ctx, appcheckout.TaskCancelOrder)
	if err != nil || claimed != 1 {
		t.Fatal("отмена должна попасть в outbox", claimed, err)
	}
	result := <-executor.Results()
	executor.Wait()
	if !errors.Is(result.Err, down) || result.FailureReason != "" {
		t.Fatal("временный отказ должен отложить задачу", result)
	}

	e.platform.Fail(first.TenantID, nil)
	e.clock.Advance(time.Second)
	claimed, _, err = executor.Refill(ctx, appcheckout.TaskCancelOrder)
	if err != nil || claimed != 1 {
		t.Fatal("задача должна созреть после backoff", claimed, err)
	}
	result = <-executor.Results()
	executor.Wait()
	if result.Err != nil || groupStatuses(t, e, state.ID)[0] != checkout.GroupReturned {
		t.Fatal("повтор должен применить отмену магазина", result)
	}
}

func TestPaidCancellationTaskParksShopRefusal(t *testing.T) {
	e := setup(t)
	state := paidPurchase(t, e)
	tenant := state.Groups[0].TenantID
	ctx := context.Background()
	e.platform.Fail(tenant, checkout.ErrOrderNotCancellable)
	_, err := e.service.CancelPaidOrder(ctx, buyerID, state.ID, tenant)
	if !errors.Is(err, checkout.ErrOrderNotCancellable) {
		t.Fatal(err)
	}

	executor := appcheckout.NewExecutor(e.store, e.clock, e.service, nil, 3)
	e.clock.Advance(time.Minute)
	claimed, _, err := executor.Refill(ctx, appcheckout.TaskCancelOrder)
	if err != nil || claimed != 1 {
		t.Fatal(claimed, err)
	}
	result := <-executor.Results()
	executor.Wait()
	if result.FailureReason != checkout.ErrOrderNotCancellable.Key() {
		t.Fatal("отказ магазина завершает задачу без повтора", result)
	}
	if groupStatuses(t, e, state.ID)[0] != checkout.GroupPaid {
		t.Fatal("отклонённая отмена не меняет статус оплаченного заказа")
	}
}

func TestBuyerRequestsReturnOnceAndSeesRejection(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	state := paidPurchase(t, e)
	first := state.Groups[0]
	_, err := e.service.RequestReturn(ctx, buyerID, state.ID, first.TenantID, checkout.ReturnDefective)
	if !errors.Is(err, checkout.ErrReturnUnavailable) {
		t.Fatal("неполученный заказ не возвращают заявкой", err)
	}
	e.platform.SetOrderStatus(first.OrderID, checkout.GroupDelivered, "")
	if err := announceOrder(ctx, e, first.TenantID, state.ID, first.OrderID); err != nil {
		t.Fatal(err)
	}
	_, err = e.service.RequestReturn(ctx, buyerID, state.ID, first.TenantID, "unknown")
	if !errors.Is(err, checkout.ErrReturnReason) {
		t.Fatal("причина — только из словаря", err)
	}
	requested, err := e.service.RequestReturn(ctx, buyerID, state.ID, first.TenantID, checkout.ReturnDefective)
	group := requested.Groups[0]
	if err != nil || group.Status != checkout.GroupDelivered || group.ReturnRequest == nil {
		t.Fatalf("заявка не меняет статус заказа: %+v %v", group, err)
	}
	calls := e.platform.ActionCalls(first.TenantID)
	if _, err := e.service.RequestReturn(ctx, buyerID, state.ID, first.TenantID, checkout.ReturnNotFit); err != nil ||
		e.platform.ActionCalls(first.TenantID) != calls {
		t.Fatal("повтор открытой заявки не создаёт вторую", err)
	}

	order, err := e.platform.GetOrder(ctx, first.TenantID, first.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	rejection := *order.ReturnRequest
	rejection.Status, rejection.Comment = checkout.ReturnRejected, "Следов брака нет"
	order.ReturnRequest, order.Revision = &rejection, order.Revision+1
	if err := applyEvent(ctx, e, first.TenantID, state.ID, order); err != nil {
		t.Fatal(err)
	}
	seen, err := e.service.Get(ctx, buyerID, state.ID)
	if err != nil || seen.Groups[0].ReturnRequest.Comment != "Следов брака нет" {
		t.Fatalf("покупатель видит объяснение магазина: %+v %v", seen.Groups[0].ReturnRequest, err)
	}
	_, err = e.service.RequestReturn(ctx, buyerID, state.ID, first.TenantID, checkout.ReturnDefective)
	if !errors.Is(err, checkout.ErrReturnUnavailable) {
		t.Fatal("решённую заявку повторно не подают", err)
	}
}

func (deniedActions) Allow(context.Context, string, int, time.Duration) (bool, time.Duration, error) {
	return false, time.Minute, nil
}

func TestBuyerActionsAreLimitedBeforeShopCall(t *testing.T) {
	e := setup(t)
	state := paidPurchase(t, e)
	first := state.Groups[0]
	e.service.SetActionLimiter(deniedActions{})
	_, err := e.service.CancelPaidOrder(context.Background(), buyerID, state.ID, first.TenantID)
	if !errors.Is(err, checkout.ErrTooManyActions) || e.platform.ActionCalls(first.TenantID) != 0 {
		t.Fatal("лимит срабатывает до запроса магазину", err)
	}
}
