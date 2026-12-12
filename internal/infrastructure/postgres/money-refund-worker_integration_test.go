//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	apprefund "github.com/proshop-app/proshop-marketplace/internal/application/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/random"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

type stalledCash struct {
	ports.RefundCash
	started chan struct{}
	done    chan struct{}
}

type faultCash struct {
	ports.RefundCash
	call   int
	failAt int
	loseAt int
}

type stopAfterCash struct {
	ports.RefundCash
	stop   context.CancelFunc
	result moneyrefund.CashResult
}

func (c *stopAfterCash) CreateShareRefund(
	ctx context.Context, request moneyrefund.CashRequest,
) (moneyrefund.CashResult, error) {
	result, err := c.RefundCash.CreateShareRefund(ctx, request)
	if err == nil {
		c.result = result
		c.stop()
	}
	return result, err
}

func (c stalledCash) CreateShareRefund(
	ctx context.Context, request moneyrefund.CashRequest,
) (moneyrefund.CashResult, error) {
	if request.TenantID == "t1" {
		close(c.started)
		select {
		case <-ctx.Done():
			return moneyrefund.CashResult{}, ctx.Err()
		case <-c.done:
		}
	}
	return c.RefundCash.CreateShareRefund(ctx, request)
}

func (c *faultCash) CreateShareRefund(
	ctx context.Context, request moneyrefund.CashRequest,
) (moneyrefund.CashResult, error) {
	c.call++
	if c.call == c.failAt {
		return moneyrefund.CashResult{
			Address:    request.Address,
			RefundID:   request.RefundID,
			AttemptKey: request.AttemptKey,
			Account:    request.Account,
			Currency:   request.Currency,
			Amount:     request.Calculation.Amount,
			ID:         "declined:" + request.AttemptKey,
			State:      moneyrefund.Failed,
			At:         at(11),
		}, nil
	}
	result, err := c.RefundCash.CreateShareRefund(ctx, request)
	if c.call == c.loseAt && err == nil {
		return moneyrefund.CashResult{}, context.DeadlineExceeded
	}
	return result, err
}

func TestMoneyRefundWorkerIsolatesBusyTenant(t *testing.T) {
	b := newRefundBench(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cash := stalledCash{RefundCash: b.cash, started: make(chan struct{}), done: make(chan struct{})}
	service := apprefund.NewService(b.uow, b.clock, random.IDs{}, cash, b.seller, b.queries, b.observer)
	worker := apprefund.NewWorker(b.queue, b.clock, service, 5)
	defer func() {
		cancel()
		worker.Wait()
	}()
	for i := range 4 {
		purchase, orders := b.paidPurchase(t, 105+i)
		fact := unclaimedFact(purchase, "t1", orders["t1"])
		if err := service.ApplyFact(ctx, string(purchase), fact); err != nil {
			t.Fatal(err)
		}
	}
	purchase, orders := b.paidPurchase(t, 110)
	if n, _, err := worker.Refill(ctx, apprefund.TaskExecute); err != nil || n != 1 {
		t.Fatalf("занято одно место на магазин: %d, %v", n, err)
	}
	select {
	case <-cash.started:
	case <-time.After(time.Second):
		t.Fatal("первая касса не начала ожидание")
	}
	fact := unclaimedFact(purchase, "t2", orders["t2"])
	if err := service.ApplyFact(ctx, string(purchase), fact); err != nil {
		t.Fatal(err)
	}
	if n, _, err := worker.Refill(ctx, apprefund.TaskExecute); err != nil || n != 1 {
		t.Fatalf("второй магазин занял своё место: %d, %v", n, err)
	}
	select {
	case result := <-worker.Results():
		if result.Task.TenantID != "t2" || result.Err != nil {
			t.Fatalf("результат соседнего продавца: %+v", result)
		}
	case <-time.After(time.Second):
		t.Fatal("зависшая касса задержала соседнего продавца")
	}
	page, err := service.List(ctx, moneyrefund.Succeeded, "t2", "", "")
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("выплата другому продавцу: %+v, %v", page, err)
	}
	close(cash.done)
}

func TestMoneyRefundRetryCommandAndLostCashReply(t *testing.T) {
	ctx := context.Background()
	b := newRefundBench(t)
	cash := &faultCash{RefundCash: b.cash, failAt: 1, loseAt: 2}
	b.refunds = apprefund.NewService(b.uow, b.clock, random.IDs{}, cash, b.seller, b.queries, b.observer)
	purchase, orders := b.paidPurchase(t, 111)
	fact := unclaimedFact(purchase, "t1", orders["t1"])
	if err := b.refunds.ApplyFact(ctx, "orders:0:111", fact); err != nil {
		t.Fatal(err)
	}
	b.execute(t, apprefund.TaskExecute)
	b.counter.reset()
	page, err := b.refunds.List(ctx, "", "", "", "")
	if err != nil || len(page.Items) != 1 || page.Items[0].State != moneyrefund.Failed {
		t.Fatalf("отказ доступен в очереди: %+v, %v", page, err)
	}
	assertRefundSQL(t, b, "operator-page", 1)
	o := page.Items[0]
	b.counter.reset()
	detail, err := b.refunds.Detail(ctx, o.ID, "", "1")
	if err != nil || !detail.CanRetry || !detail.Share.Reserved.IsZero() || len(detail.Attempts) != 1 {
		t.Fatalf("снят активный резерв: %+v, %v", detail, err)
	}
	assertRefundSQL(t, b, "operator-detail-with-attempts", 2)
	command := ports.RefundCommand{
		ID:              random.IDs{}.NewUUID(),
		RefundID:        o.ID,
		ExpectedVersion: o.Version,
		Actor:           "operator-1",
	}
	b.counter.reset()
	accepted, err := b.refunds.Retry(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	assertRefundSQL(t, b, "operator-retry", 6)
	b.counter.reset()
	repeated, err := b.refunds.Retry(ctx, command)
	if err != nil || !accepted.At.Equal(repeated.At) || accepted.AcceptedVersion != repeated.AcceptedVersion {
		t.Fatalf("команда идемпотентна: %+v, %v", repeated, err)
	}
	assertRefundSQL(t, b, "operator-retry-duplicate", 1)

	command.ExpectedVersion++
	if _, err := b.refunds.Retry(ctx, command); !errors.Is(err, moneyrefund.ErrConflict) {
		t.Fatalf("подмена команды: %v", err)
	}
	b.execute(t, apprefund.TaskExecute)
	detail, err = b.refunds.Detail(ctx, o.ID, "", "1")
	if err != nil || len(detail.Attempts) != 1 || detail.Attempts[0].LastError != context.DeadlineExceeded.Error() ||
		detail.Stage != moneyrefund.Processing {
		t.Fatalf("причина потерянного ответа кассы: %+v, %v", detail, err)
	}
	b.clock.Advance(16 * time.Second)
	b.execute(t, apprefund.TaskExecute)
	detail, err = b.refunds.Detail(ctx, o.ID, "", "1")
	if err != nil || detail.State != moneyrefund.Succeeded || detail.Attempt != 2 ||
		detail.AttemptsBefore != 2 || cash.call != 3 || detail.Share.Succeeded.Kopecks() != 10000 ||
		len(detail.Attempts) != 1 || detail.Attempts[0].LastError != context.DeadlineExceeded.Error() {
		t.Fatalf("восстановление тестовой попытки: %+v, вызовов %d, %v", detail, cash.call, err)
	}
}

func TestMoneyRefundRestartsAfterCashAnswerBeforeCommit(t *testing.T) {
	ctx := context.Background()
	b := newRefundBench(t)
	purchase, orders := b.paidPurchase(t, 117)
	fact := unclaimedFact(purchase, "t1", orders["t1"])
	if err := b.refunds.ApplyFact(ctx, "orders:0:117", fact); err != nil {
		t.Fatal(err)
	}
	running, stop := context.WithCancel(ctx)
	defer stop()
	cash := &stopAfterCash{RefundCash: b.cash, stop: stop}
	service := apprefund.NewService(b.uow, b.clock, random.IDs{}, cash, b.seller, b.queries, b.observer)
	task := b.claimRefund(t, time.Minute)
	err := service.Execute(running, task)
	if !errors.Is(err, context.Canceled) || cash.result.State != moneyrefund.Succeeded {
		t.Fatalf("остановка после сохранённого ответа кассы: %+v, %v", cash.result, err)
	}

	id := cash.result.RefundID
	detail, err := b.refunds.Detail(ctx, id, "", "")
	if err != nil || detail.Stage != moneyrefund.Sending || detail.Share.Reserved.Kopecks() != 10000 ||
		len(detail.Attempts) != 1 || detail.Attempts[0].ProviderID != "" {
		t.Fatalf("ответ попал в операцию до перезапуска: %+v, %v", detail, err)
	}
	b.clock.Advance(time.Minute + time.Second)
	b.cash = postgres.NewTestRefundCash(core.Single(b.pool), b.clock)
	b.refunds = apprefund.NewService(b.uow, b.clock, random.IDs{}, b.cash, b.seller, b.queries, b.observer)
	b.execute(t, apprefund.TaskExecute)
	detail, err = b.refunds.Detail(ctx, id, "", "")
	if err != nil || detail.State != moneyrefund.Succeeded || detail.Share.Succeeded.Kopecks() != 10000 ||
		len(detail.Attempts) != 1 || detail.Attempts[0].ProviderID != cash.result.ID {
		t.Fatalf("повтор потерянного результата с тем же ключом: %+v, %v", detail, err)
	}
}

func TestMoneyRefundWaitsForConfirmedShare(t *testing.T) {
	ctx := context.Background()
	b := newRefundBench(t)
	c := b.orderedPurchase(t, 112)
	group := c.Groups()[0]
	fact := unclaimedFact(c.ID(), group.TenantID, group.OrderID)
	payment := moneyrefund.Payment{
		Address: fact.Address,
		Amount:  group.Goods,
		Lines:   []moneyrefund.PaidLine{{ItemID: "p1", Quantity: 1, Paid: group.Goods}},
	}
	b.counter.reset()
	if err := b.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return tx.MoneyRefunds().Capture(ctx, fact.PurchaseID, []moneyrefund.Payment{payment})
	}); err != nil {
		t.Fatal(err)
	}
	assertRefundSQL(t, b, "capture-shares", 2)
	if err := b.refunds.ApplyFact(ctx, "orders:0:112", fact); err != nil {
		t.Fatal(err)
	}
	page, err := b.refunds.List(ctx, moneyrefund.Pending, "", "", "")
	if err != nil || len(page.Items) != 1 || page.Items[0].Stage != moneyrefund.CheckingPayment {
		t.Fatalf("ожидание оплаты: %+v %v", page, err)
	}
	b.clock.Advance(16 * time.Minute)
	b.execute(t, apprefund.TaskExecute)
	b.counter.reset()
	if err := b.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		paid := map[ids.TenantID]string{group.TenantID: group.OrderID}
		return tx.MoneyRefunds().Confirm(ctx, fact.PurchaseID, paid, b.clock.Now())
	}); err != nil {
		t.Fatal(err)
	}
	assertRefundSQL(t, b, "confirm-and-wake-share", 1)
	b.execute(t, apprefund.TaskExecute)
	b.execute(t, apprefund.TaskExecute)
	got, err := b.refunds.Detail(ctx, page.Items[0].ID, "", "")
	if err != nil || got.State != moneyrefund.Succeeded || got.Calculation.Amount != money.FromKopecks(10000) {
		t.Fatalf("поздняя оплата будит прежнее основание: %+v, %v", got, err)
	}
}

func TestMoneyRefundFencesExpiredLease(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := newRefundBench(t)
	purchase, orders := b.paidPurchase(t, 113)
	fact := unclaimedFact(purchase, "t1", orders["t1"])
	if err := b.refunds.ApplyFact(ctx, "orders:0:113", fact); err != nil {
		t.Fatal(err)
	}
	stalled := stalledCash{RefundCash: b.cash, started: make(chan struct{}), done: make(chan struct{})}
	first := apprefund.NewService(b.uow, b.clock, random.IDs{}, stalled, b.seller, b.queries, b.observer)
	firstTask := b.claimRefund(t, time.Second)
	done := make(chan error, 1)
	safego.Go("refund.test-first-worker", func() { done <- first.Execute(ctx, firstTask) })
	select {
	case <-stalled.started:
	case <-time.After(time.Second):
		t.Fatal("первая попытка не дошла до вызова кассы")
	}
	b.clock.Advance(2 * time.Second)
	secondTask := b.claimRefund(t, time.Minute)
	if secondTask.ID != firstTask.ID || secondTask.Attempts == firstTask.Attempts {
		t.Fatalf("lease не обновился: %d/%d", firstTask.Attempts, secondTask.Attempts)
	}
	if err := b.refunds.Execute(ctx, secondTask); err != nil {
		t.Fatal(err)
	}
	close(stalled.done)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	err := b.queue.Complete(ctx, firstTask.ID, firstTask.Attempts, b.clock.Now())
	if !errors.Is(err, ports.ErrTaskClaimConflict) {
		t.Fatalf("просроченный lease завершил чужую задачу: %v", err)
	}
	page, err := b.refunds.List(ctx, moneyrefund.Succeeded, "t1", "", "")
	if err != nil || len(page.Items) != 1 || page.Items[0].Amount.Kopecks() != 10000 {
		t.Fatalf("ожидалась одна выплата: %+v, %v", page, err)
	}
	info, err := b.refunds.Detail(ctx, page.Items[0].ID, "", "")
	if err != nil || len(info.Attempts) != 1 || info.Share.Succeeded.Kopecks() != 10000 {
		t.Fatalf("история дублировалась: %+v, %v", info, err)
	}
}

func TestMoneyRefundProjectionFencesLeaseAndVersion(t *testing.T) {
	ctx := context.Background()
	b := newRefundBench(t)
	purchase, orders := b.paidPurchase(t, 118)
	fact := unclaimedFact(purchase, "t1", orders["t1"])
	if err := b.refunds.ApplyFact(ctx, "orders:0:118", fact); err != nil {
		t.Fatal(err)
	}

	first := b.claimMoneyTask(t, apprefund.TaskProjection, time.Second)
	complete, err := b.refunds.Project(ctx, first)
	if err != nil || complete == nil {
		t.Fatalf("не отправилась первая проекция: %v", err)
	}
	b.clock.Advance(2 * time.Second)
	second := b.claimMoneyTask(t, apprefund.TaskProjection, time.Minute)
	firstResolution := ports.ResolveTask(first, nil, b.clock.Now(), 5)
	if err := complete(ctx, firstResolution); !errors.Is(err, ports.ErrTaskClaimConflict) {
		t.Fatalf("первая аренда завершила чужую: %v", err)
	}
	complete, err = b.refunds.Project(ctx, second)
	if err != nil || complete == nil {
		t.Fatalf("не отправился повтор проекции: %v", err)
	}

	b.execute(t, apprefund.TaskExecute)
	if err := complete(ctx, ports.ResolveTask(second, nil, b.clock.Now(), 5)); err != nil {
		t.Fatal(err)
	}
	projection := b.seller.projections[0]
	id := projection.Refund.MoneyRefund.ID
	work, err := b.queries.Detail(ctx, id)
	if err != nil || work.Operation.State != moneyrefund.Succeeded || work.Operation.Delivery != moneyrefund.Pending {
		t.Fatalf("устаревшая проекция отметила новую версию: %+v, %v", work.Operation, err)
	}
	b.execute(t, apprefund.TaskProjection)
	work, err = b.queries.Detail(ctx, id)
	if err != nil || work.Operation.Delivery != "applied" || len(b.seller.projections) != 3 {
		t.Fatalf("новая версия не доставлена: %+v, %v", work.Operation, err)
	}
}

func TestMoneyRefundProjectionPersistsDeliveryFailures(t *testing.T) {
	ctx := context.Background()
	b := newRefundBench(t)
	purchase, orders := b.paidPurchase(t, 119)
	fact := unclaimedFact(purchase, "t1", orders["t1"])
	if err := b.refunds.ApplyFact(ctx, "orders:0:119", fact); err != nil {
		t.Fatal(err)
	}

	temporary := errs.New(errs.Unavailable, "seller.unavailable", "Магазин временно недоступен.")
	b.seller.err = temporary.Wrap(errors.New("непубличное тело ответа"))
	b.counter.reset()
	first := b.claimMoneyTask(t, apprefund.TaskProjection, time.Minute)
	complete, err := b.refunds.Project(ctx, first)
	if !errors.Is(err, temporary) || complete == nil || err.Error() != "unavailable" {
		t.Fatalf("ожидался временный отказ с безопасной диагностикой: %v", err)
	}
	if err := complete(ctx, ports.ResolveTask(first, err, b.clock.Now(), 5)); err != nil {
		t.Fatal(err)
	}
	assertRefundSQL(t, b, "projection-temporary-failure", 3)

	id := b.seller.projections[0].Refund.MoneyRefund.ID
	requireProjectionDiagnostic(t, b, id, moneyrefund.Pending, temporary.Error())
	b.clock.Advance(2 * time.Second)
	b.seller.err = moneyrefund.ErrConflict
	b.execute(t, apprefund.TaskProjection)
	assertRefundSQL(t, b, "projection-terminal-failure", 3)
	requireProjectionDiagnostic(t, b, id, "review", moneyrefund.ErrConflict.Error())

	calls := b.observer.calls
	if len(calls) != 2 || calls[0].Outcome != ports.RefundCallUnknown ||
		calls[1].Outcome != ports.RefundCallConflict || calls[1].RefundID != id ||
		calls[1].TenantID != "t1" || calls[1].Attempt != 2 || calls[1].ErrorClass != "conflict" {
		t.Fatalf("наблюдение за доставкой: %+v", calls)
	}
}

func requireProjectionDiagnostic(t *testing.T, b *refundBench, id ids.UUID, state, cause string) {
	t.Helper()
	detail, err := b.refunds.Detail(context.Background(), id, "", "")
	if err != nil || detail.Delivery != state || detail.DeliveryError != cause {
		t.Fatalf("диагностика доставки: %+v, %v", detail, err)
	}
	raw, err := json.Marshal(detail)
	if err != nil || !strings.Contains(string(raw), "projectionDeliveryError") {
		t.Fatalf("в карточке отсутствует поле диагностики: %v", err)
	}
}

func (b *refundBench) claimRefund(t *testing.T, lease time.Duration) ports.Task {
	t.Helper()
	return b.claimMoneyTask(t, apprefund.TaskExecute, lease)
}

func (b *refundBench) claimMoneyTask(t *testing.T, kind string, lease time.Duration) ports.Task {
	t.Helper()
	now := b.clock.Now()
	claimed, err := b.queue.Claim(context.Background(), ports.ClaimRequest{
		Kinds:      []string{kind},
		Limit:      1,
		PerTenant:  1,
		Now:        now,
		LeaseUntil: now.Add(lease),
	})
	if err != nil || len(claimed.Tasks) != 1 {
		t.Fatalf("не взята денежная задача: %+v, %v", claimed, err)
	}
	return claimed.Tasks[0]
}
