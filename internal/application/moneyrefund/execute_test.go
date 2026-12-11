package moneyrefund

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
)

type refundCashFunc struct {
	ports.RefundCash
	create func(context.Context) (moneyrefund.CashResult, error)
}

type lastRefundCall struct {
	call ports.RefundCall
}

func (c refundCashFunc) CreateShareRefund(
	ctx context.Context, _ moneyrefund.CashRequest,
) (moneyrefund.CashResult, error) {
	return c.create(ctx)
}

func (c *lastRefundCall) RecordRefundCall(_ context.Context, call ports.RefundCall) {
	c.call = call
}

func TestCallCashTimeoutUsesPortClock(t *testing.T) {
	clock := fake.NewClock(time.Unix(1, 0)).Scheduler()
	wantDeadline := clock.Now().Add(providerTimeout)
	cash := refundCashFunc{create: func(ctx context.Context) (moneyrefund.CashResult, error) {
		if deadline, ok := ctx.Deadline(); !ok || !deadline.Equal(wantDeadline) {
			t.Fatalf("срок контроля кассы: %v, нужен %v", deadline, wantDeadline)
		}
		return moneyrefund.CashResult{}, clock.Expire(ctx)
	}}
	observer := &lastRefundCall{}
	service := NewService(nil, clock, nil, cash, nil, nil, observer)
	attempt := moneyrefund.Attempt{
		Number: 3,
		Request: moneyrefund.CashRequest{
			Address:  moneyrefund.Address{TenantID: "t1"},
			RefundID: "refund-1",
		},
	}

	result := service.callCash(context.Background(), attempt)
	if result.State != moneyrefund.Unknown || result.LastError != context.DeadlineExceeded.Error() {
		t.Fatalf("таймаут кассы: %+v", result)
	}
	want := ports.RefundCall{
		TenantID:   "t1",
		RefundID:   "refund-1",
		Attempt:    3,
		Channel:    ports.RefundCallCash,
		Outcome:    ports.RefundCallUnknown,
		ErrorClass: "deadline_exceeded",
	}
	if observer.call != want {
		t.Fatalf("наблюдение за кассой: %+v, нужно %+v", observer.call, want)
	}
}

func TestCallCashConflictStoresSafeCause(t *testing.T) {
	conflict := moneyrefund.ErrConflict.WithMessage("Ключ попытки связан с другим запросом.")
	cash := refundCashFunc{create: func(context.Context) (moneyrefund.CashResult, error) {
		return moneyrefund.CashResult{}, conflict.Wrap(errors.New("непубличное тело ответа"))
	}}
	observer := &lastRefundCall{}
	clock := fake.NewClock(time.Unix(1, 0)).Scheduler()
	service := NewService(nil, clock, nil, cash, nil, nil, observer)

	result := service.callCash(context.Background(), moneyrefund.Attempt{})
	if result.State != moneyrefund.Reconciling || result.LastError != conflict.Error() {
		t.Fatalf("конфликт кассы: %+v", result)
	}
	if observer.call.Outcome != ports.RefundCallConflict || observer.call.ErrorClass != "conflict" {
		t.Fatalf("наблюдение за конфликтом кассы: %+v", observer.call)
	}
}
