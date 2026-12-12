//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"sync"

	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	apprefund "github.com/proshop-app/proshop-marketplace/internal/application/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	appreturns "github.com/proshop-app/proshop-marketplace/internal/application/returns"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/random"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

type refundProjectionRecorder struct {
	projections []moneyrefund.Projection
	err         error
}

type refundCallRecorder struct {
	mu    sync.Mutex
	calls []ports.RefundCall
}

type refundBench struct {
	*orderEventBench
	refunds  *apprefund.Service
	returns  *appreturns.Service
	queries  *postgres.RefundQueries
	reader   *postgres.ReturnQueries
	seller   *refundProjectionRecorder
	cash     *postgres.TestRefundCash
	queue    *postgres.TaskQueue
	observer *refundCallRecorder
}

func newRefundBench(t *testing.T) *refundBench {
	t.Helper()
	bench := newOrderEventBench(t)
	class := core.Single(bench.pool)
	b := &refundBench{
		orderEventBench: bench,
		queries:         postgres.NewRefundQueries(class, class),
		reader:          postgres.NewReturnQueries(class),
		seller:          &refundProjectionRecorder{},
		cash:            postgres.NewTestRefundCash(class, bench.clock),
		queue:           postgres.NewTaskQueue(class),
		observer:        &refundCallRecorder{},
	}
	b.refunds = apprefund.NewService(b.uow, b.clock, random.IDs{}, b.cash, b.seller, b.queries, b.observer)
	b.returns = appreturns.NewService(b.uow, b.reader, nil, nil, b.clock).WithMoneyRefunds(b.refunds)
	return b
}

func (r *refundProjectionRecorder) PutMoneyRefundProjection(
	_ context.Context, _ moneyrefund.Address, projection moneyrefund.Projection,
) error {
	r.projections = append(r.projections, projection)
	return r.err
}

func (r *refundCallRecorder) RecordRefundCall(_ context.Context, call ports.RefundCall) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, call)
}

func TestMoneyRefundSQLAndBuyerJoins(t *testing.T) {
	ctx := context.Background()
	b := newRefundBench(t)
	purchase, orders := b.paidPurchase(t, 90)
	event := refundEvent(t, b, purchase, "t1", orders["t1"])
	b.counter.reset()
	if err := b.returns.ApplyEvent(ctx, event); err != nil {
		t.Fatal(err)
	}
	assertRefundSQL(t, b, "receipt-intake", 7)

	b.counter.reset()
	if err := b.returns.ApplyEvent(ctx, event); err != nil {
		t.Fatal(err)
	}
	assertRefundSQL(t, b, "transport-duplicate", 2)

	newEvent := event
	newEvent.EventID = "refund:0:2"
	newEvent.Snapshot.Revision++
	b.counter.reset()
	if err := b.returns.ApplyEvent(ctx, newEvent); err != nil {
		t.Fatal(err)
	}
	assertRefundSQL(t, b, "basis-duplicate", 4)

	page, err := b.refunds.List(ctx, "all", "t1", "", "")
	if err != nil || len(page.Items) != 1 || page.Items[0].Version != 1 ||
		page.Items[0].Amount == nil || page.Items[0].Amount.Kopecks() != 10000 {
		t.Fatalf("повтор основания создал или изменил операцию: %+v, %v", page, err)
	}
	b.execute(t, apprefund.TaskExecute)
	assertRefundSQL(t, b, "execute-with-stub", 14)
	b.execute(t, apprefund.TaskProjection)
	assertRefundSQL(t, b, "projection", 3)
	if len(b.seller.projections) != 1 || b.seller.projections[0].Refund.MoneyRefund.State != moneyrefund.Succeeded {
		t.Fatalf("проекция продавцу: %+v", b.seller.projections)
	}

	b.assertBuyerReads(t, purchase, event)
}

func (b *refundBench) assertBuyerReads(t *testing.T, purchase ids.UUID, event appreturns.Event) {
	t.Helper()
	ctx := context.Background()
	b.counter.reset()
	page, err := b.returns.List(ctx, buyerA, purchase, "", "")
	if err != nil || len(page.Items) != 1 || page.Items[0].MoneyRefund == nil {
		t.Fatalf("список заявок: %+v, %v", page, err)
	}
	assertRefundSQL(t, b, "return-page", 1)

	b.counter.reset()
	card, err := b.returns.Get(ctx, buyerA, purchase, "t1", event.Snapshot.ID)
	if err != nil || card.MoneyRefund == nil || card.MoneyRefund.State != moneyrefund.Succeeded ||
		card.MoneyRefund.Amount == nil || card.MoneyRefund.Amount.Kopecks() != 10000 {
		t.Fatalf("карточка заявки: %+v, %v", card.MoneyRefund, err)
	}
	assertRefundSQL(t, b, "return-detail", 1)
	if _, err := b.returns.Get(ctx, buyerB, purchase, "t1", event.Snapshot.ID); !errors.Is(err, returns.ErrNotFound) {
		t.Fatalf("чужая заявка: %v", err)
	}

	b.counter.reset()
	p, err := b.service.Get(ctx, buyerA, purchase)
	if err != nil {
		t.Fatal(err)
	}
	groups := make(map[ids.TenantID]*moneyrefund.Summary)
	for _, group := range p.Groups {
		groups[group.TenantID] = group.MoneyRefundSummary
	}
	if groups["t1"] == nil || groups["t1"].Succeeded.Kopecks() != 10000 || groups["t2"] != nil {
		t.Fatalf("сводки долей: %+v", groups)
	}
	assertRefundSQL(t, b, "checkout-detail", 4)

	b.counter.reset()
	list, err := b.service.PurchaseViews(ctx, buyerA, "", func(view appcheckout.View) ([]byte, error) {
		return []byte("{}"), nil
	})
	if err != nil || len(list.Items) == 0 {
		t.Fatalf("список покупок: %+v, %v", list, err)
	}
	assertRefundSQL(t, b, "purchase-page", 4)
}

func refundEvent(
	t *testing.T, b *refundBench, purchase ids.UUID, tenant ids.TenantID, order string,
) appreturns.Event {
	t.Helper()
	snapshot := seedFulfilledReturn(t, b.reader, purchase, tenant)
	snapshot.OrderID = order
	snapshot.Items = []returns.SnapshotItem{{Item: returns.Item{ItemID: "p1", Quantity: 1}}}
	snapshot.Receipt.Items[0].DifferenceQuantity = 0
	snapshot.Receipt.Items[0].AcceptedQuantity = 1
	return appreturns.Event{
		EventID:                 "refund:0:1",
		PurchaseID:              purchase,
		MoneyRefundBasisVersion: 1,
		Snapshot:                snapshot,
	}
}

func assertRefundSQL(t *testing.T, b *refundBench, label string, maximum int) {
	t.Helper()
	b.counter.log(t, label)
	nontransactional := b.counter.total() - b.counter.counts["BEGIN"] -
		b.counter.counts["COMMIT"] - b.counter.counts["ROLLBACK"]
	if nontransactional > maximum {
		t.Fatalf("%s: SQL %d, бюджет %d", label, nontransactional, maximum)
	}
}

func (b *refundBench) execute(t *testing.T, kind string) {
	t.Helper()
	ctx := context.Background()
	b.counter.reset()
	task := b.claimMoneyTask(t, kind, time.Minute)
	var err error
	switch kind {
	case apprefund.TaskExecute:
		err = b.refunds.Execute(ctx, task)
	case apprefund.TaskProjection:
		complete, err := b.refunds.Project(ctx, task)
		if err != nil {
			t.Fatal(err)
		}
		if complete != nil {
			if err := complete(ctx, ports.ResolveTask(task, nil, b.clock.Now(), 5)); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := b.queue.Complete(ctx, task.ID, task.Attempts, b.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestMoneyRefundOldPaymentAndUnclaimed(t *testing.T) {
	ctx := context.Background()
	b := newRefundBench(t)
	old, oldOrders := b.paidPurchase(t, 93)
	// У оплаченной до этой версии покупки не было строки платежа и сохранённых долей.
	if _, err := b.pool.Exec(ctx, "DELETE FROM marketplace_payments WHERE id = $1", old); err != nil {
		t.Fatal(err)
	}
	oldEvent := refundEvent(t, b, old, "t1", oldOrders["t1"])
	if err := b.returns.ApplyEvent(ctx, oldEvent); err != nil {
		t.Fatal(err)
	}
	card, err := b.returns.Get(ctx, buyerA, old, "t1", oldEvent.Snapshot.ID)
	if err != nil || card.MoneyRefund == nil || card.MoneyRefund.Reason != moneyrefund.PaymentUnavailable ||
		card.MoneyRefund.Amount != nil {
		t.Fatalf("старая оплата: %+v, %v", card.MoneyRefund, err)
	}
	purchase, orders := b.paidPurchase(t, 91)
	fact := unclaimedFact(purchase, "t2", orders["t2"])
	b.counter.reset()
	if err := b.refunds.ApplyFact(ctx, "orders:0:1", fact); err != nil {
		t.Fatal(err)
	}
	assertRefundSQL(t, b, "unclaimed-intake", 6)
	b.execute(t, apprefund.TaskExecute)
	page, err := b.refunds.List(ctx, moneyrefund.Succeeded, "t2", "", "")
	if err != nil || len(page.Items) != 1 || page.Items[0].Amount == nil || page.Items[0].Amount.Kopecks() != 10000 {
		t.Fatalf("платёж за невыкуп: %+v, %v", page, err)
	}
}

func unclaimedFact(purchase ids.UUID, tenant ids.TenantID, order string) moneyrefund.Fact {
	confirmed := at(2)
	return moneyrefund.Fact{
		Address: moneyrefund.Address{
			PurchaseID:         purchase,
			TenantID:           tenant,
			GroupID:            string(tenant),
			OrderID:            order,
			ExternalCheckoutID: string(purchase) + ":" + string(tenant),
		},
		Kind:               moneyrefund.Unclaimed,
		BasisID:            order,
		At:                 at(1),
		ConfirmedBy:        "employee-1",
		ConfirmedAt:        &confirmed,
		OutboundShipmentID: "shipment-1",
		Carrier:            "cdek",
	}
}

func TestMoneyRefundStubDeduplicatesAcrossRestart(t *testing.T) {
	ctx := context.Background()
	b := newRefundBench(t)
	purchase, orders := b.paidPurchase(t, 92)
	fact := unclaimedFact(purchase, "t1", orders["t1"])
	request := moneyrefund.CashRequest{
		Address:     fact.Address,
		RefundID:    random.IDs{}.NewUUID(),
		AttemptKey:  "test-1",
		Account:     moneyrefund.Test,
		Currency:    moneyrefund.RUB,
		Calculation: moneyrefund.Calculation{Amount: money.FromKopecks(9000)},
		ShareAmount: money.FromKopecks(10000),
	}
	first, err := b.cash.CreateShareRefund(ctx, request)
	if err != nil || first.State != moneyrefund.Succeeded {
		t.Fatalf("первая отправка: %+v, %v", first, err)
	}
	restarted := postgres.NewTestRefundCash(core.Single(b.pool), b.clock)
	second, err := restarted.CreateShareRefund(ctx, request)
	if err != nil || first != second {
		t.Fatalf("повтор после потери ответа: %+v, %v", second, err)
	}
	checked, err := restarted.GetShareRefund(ctx, request, first.ID)
	if err != nil || checked != first {
		t.Fatalf("адресная проверка: %+v, %v", checked, err)
	}
	request.AttemptKey = "test-2"
	rejected, err := restarted.CreateShareRefund(ctx, request)
	if err != nil || rejected.State != moneyrefund.Failed {
		t.Fatalf("потолок кассы: %+v, %v", rejected, err)
	}
}

func TestMoneyRefundConflictingFactsKeepSingleObligation(t *testing.T) {
	ctx := context.Background()
	b := newRefundBench(t)
	purchase, orders := b.paidPurchase(t, 114)
	event := refundEvent(t, b, purchase, "t1", orders["t1"])
	first := unclaimedFact(purchase, "t1", orders["t1"])
	start, done := make(chan struct{}), make(chan error, 2)
	safego.Go("refund.test-receipt", func() {
		<-start
		done <- b.returns.ApplyEvent(ctx, event)
	})
	safego.Go("refund.test-unclaimed", func() {
		<-start
		done <- b.refunds.ApplyFact(ctx, "orders:0:114", first)
	})
	close(start)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	page, err := b.refunds.List(ctx, "all", "t1", "", "1")
	if err != nil || len(page.Items) != 1 || page.NextCursor == "" {
		t.Fatalf("первая страница оснований: %+v, %v", page, err)
	}
	next, err := b.refunds.List(ctx, "all", "t1", page.NextCursor, "1")
	if err != nil || len(next.Items) != 1 || next.NextCursor != "" {
		t.Fatalf("вторая страница оснований: %+v, %v", next, err)
	}
	a, z := page.Items[0], next.Items[0]
	if (a.Amount == nil) == (z.Amount == nil) || a.ID == z.ID {
		t.Fatalf("одну сумму закрепили дважды: %+v, %+v", a, z)
	}
	b.execute(t, apprefund.TaskExecute)
	for _, item := range []apprefund.ListItem{a, z} {
		detail, err := b.refunds.Detail(ctx, item.ID, "", "")
		if err != nil || !detail.Share.Blocked || detail.Stage != moneyrefund.Reconciling || detail.Attempt > 0 {
			t.Fatalf("противоречие должно остановить отправку: %+v, %v", detail, err)
		}
	}
}

func TestMoneyRefundTwoReceiptsPayDeliveryOnce(t *testing.T) {
	ctx := context.Background()
	b := newRefundBench(t)
	c := b.orderedPurchaseWithQuantity(t, 115, 2)
	group := c.Groups()[0]
	first := refundEvent(t, b, c.ID(), group.TenantID, group.OrderID)
	second := refundEvent(t, b, c.ID(), group.TenantID, group.OrderID)
	second.Snapshot.ID, second.EventID = returnKey2, "refund:0:115"
	captureShareWithDelivery(t, b, first)

	start, done := make(chan struct{}), make(chan error, 2)
	for _, event := range []appreturns.Event{first, second} {
		safego.Go("refund.test-partial-receipt", func() {
			<-start
			done <- b.returns.ApplyEvent(ctx, event)
		})
	}
	close(start)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	b.execute(t, apprefund.TaskExecute)
	b.execute(t, apprefund.TaskExecute)

	page, err := b.refunds.List(ctx, moneyrefund.Succeeded, string(group.TenantID), "", "")
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("итог двух приёмок: %+v, %v", page, err)
	}
	firstSum, secondSum := page.Items[0], page.Items[1]
	if firstSum.Outbound == nil || secondSum.Outbound == nil || firstSum.Amount == nil || secondSum.Amount == nil ||
		firstSum.Outbound.Kopecks()+secondSum.Outbound.Kopecks() != 1250 ||
		(firstSum.Outbound.IsZero() == secondSum.Outbound.IsZero()) ||
		firstSum.Amount.Kopecks()+secondSum.Amount.Kopecks() != 21250 {
		t.Fatalf("доставка должна пройти один раз: %+v, %+v", firstSum.Detail, secondSum.Detail)
	}

	detail, err := b.refunds.Detail(ctx, firstSum.ID, "", "")
	if err != nil || detail.Share.Succeeded.Kopecks() != 21250 || !detail.Share.Reserved.IsZero() ||
		detail.Share.Accepted["p1"] != 2 {
		t.Fatalf("итог доли: %+v, %v", detail.Share, err)
	}
}

func captureShareWithDelivery(t *testing.T, b *refundBench, event appreturns.Event) {
	t.Helper()
	s := event.Snapshot
	payment := moneyrefund.Payment{
		Address: moneyrefund.Address{
			PurchaseID:         event.PurchaseID,
			TenantID:           s.TenantID,
			GroupID:            s.GroupID,
			OrderID:            s.OrderID,
			ExternalCheckoutID: s.ExternalCheckoutID,
		},
		Amount:   money.FromKopecks(21250),
		Outbound: money.FromKopecks(1250),
		Lines:    []moneyrefund.PaidLine{{ItemID: "p1", Quantity: 2, Paid: money.FromKopecks(20000)}},
	}
	err := b.uow.Do(context.Background(), func(ctx context.Context, tx ports.Tx) error {
		store := tx.MoneyRefunds()
		if err := store.Capture(ctx, event.PurchaseID, []moneyrefund.Payment{payment}); err != nil {
			return err
		}
		return store.Confirm(ctx, event.PurchaseID, map[ids.TenantID]string{s.TenantID: s.OrderID}, b.clock.Now())
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMoneyRefundShareChecksAndVersion(t *testing.T) {
	ctx := context.Background()
	b := newRefundBench(t)
	purchase, orders := b.paidPurchase(t, 116)
	fact := unclaimedFact(purchase, "t1", orders["t1"])
	var stale moneyrefund.Share
	err := b.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		work, err := tx.MoneyRefunds().ForFact(ctx, fact)
		stale = work.Share
		stale.Version++
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.refunds.ApplyFact(ctx, "orders:0:116", fact); err != nil {
		t.Fatal(err)
	}
	err = b.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return tx.MoneyRefunds().SaveShare(ctx, fact.Address, stale)
	})
	if !errors.Is(err, moneyrefund.ErrConflict) {
		t.Fatalf("устаревшая версия доли: %v", err)
	}

	const update = `UPDATE money_refund_shares SET assigned = $3, reserved = $4, succeeded = $5
		WHERE purchase_id = $1 AND tenant_id = $2`
	cases := [][3]int64{
		{10001, 0, 0},
		{10000, -1, 0},
		{10000, 0, -1},
		{10000, 5000, 5001},
	}
	for _, values := range cases {
		_, err := b.pool.Exec(ctx, update, purchase, "t1", values[0], values[1], values[2])
		var failure *pgconn.PgError
		if !errors.As(err, &failure) || failure.Code != "23514" {
			t.Fatalf("PostgreSQL принял недопустимые суммы %v: %v", values, err)
		}
	}
}
