//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

const hideCheckoutGroups = `ALTER TABLE checkout_groups RENAME TO unavailable_checkout_groups`

type buyerActionFixture struct {
	pool     *pgxpool.Pool
	uow      *postgres.UnitOfWork
	sql      *checkoutQueryCounter
	calls    *shopCallCounter
	clock    *fake.Clock
	platform *fake.Platform
	service  *appcheckout.Service
	id       ids.UUID
}

type shopCallCounter struct {
	mu     sync.Mutex
	counts map[string]int
}

type paidCancellationReadTrace struct {
	checkoutQueryCounter
	beforeGroups func()
}

type paidCancellationReadCase struct {
	name       string
	beforeRead func(*testing.T, buyerActionFixture)
	wantError  error
	wantSQL    map[string]int
}

// TestCheckoutBuyerActionSQL измеряет команды pgx, включая BEGIN/COMMIT, и вызовы магазинов.
// В покупке два магазина, тариф свежий, покупатель уже выбрал ПВЗ.
func TestCheckoutBuyerActionSQL(t *testing.T) {
	ctx := context.Background()
	f := newBuyerActionFixture(t)
	f.confirm(ctx, t)
	f.prepareOrders(ctx, t)
	f.readAndPay(ctx, t)
	f.cancelPaidUnconfirmed(ctx, t)
	f.runCancellationExecutor(ctx, t)
}

// TestPaidCancellationRetriesChangedCheckoutVersion фиксирует V+1 перед чтением групп версии V.
func TestPaidCancellationRetriesChangedCheckoutVersion(t *testing.T) {
	for _, tc := range []paidCancellationReadCase{
		{
			name:    "обычный путь",
			wantSQL: map[string]int{"BEGIN": 2, "COMMIT": 2, "SELECT": 4, "UPDATE": 2},
		},
		{
			name:       "другой магазин сохранил новую версию",
			beforeRead: advanceUnpaidCancellation,
			wantSQL:    map[string]int{"BEGIN": 3, "COMMIT": 2, "ROLLBACK": 1, "SELECT": 6, "UPDATE": 2},
		},
		{
			name:       "у той же версии нет групп",
			beforeRead: removePaidCancellationGroups,
			wantError:  checkout.ErrUnreadable,
			wantSQL:    map[string]int{"BEGIN": 1, "ROLLBACK": 1, "SELECT": 2},
		},
		{
			name:       "PostgreSQL вернул ошибку",
			beforeRead: hidePaidCancellationGroups,
			wantError:  &pgconn.PgError{Code: "42P01"},
			wantSQL:    map[string]int{"BEGIN": 1, "ROLLBACK": 1, "SELECT": 2},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkPaidCancellationRead(t, tc)
		})
	}
}

func checkPaidCancellationRead(t *testing.T, tc paidCancellationReadCase) {
	t.Helper()
	ctx := context.Background()
	f := newBuyerActionFixture(t)
	f.confirm(ctx, t)
	f.prepareOrders(ctx, t)
	f.readAndPay(ctx, t)
	task := f.paidCancellationTask(t)
	trace := &paidCancellationReadTrace{}
	if tc.beforeRead != nil {
		trace.beforeGroups = func() { tc.beforeRead(t, f) }
	}
	trace.reset()
	f.calls.reset()
	uow := checkoutListUnitOfWork(t, f.pool, trace)
	service := appcheckout.NewService(uow, f.platform, nil, nil, nil, f.clock, appcheckout.Config{})
	err := service.HandleOrderTask(ctx, task)
	trace.assert(t, "paid-cancellation-read", tc.wantSQL)
	assertPaidCancellationReadError(t, err, tc.wantError)
	if tc.wantError == nil && err == nil {
		f.calls.assert(t, "paid-cancellation-read", map[string]int{"cancel_paid_order": 1})
		state, err := f.service.Get(ctx, buyerA, f.id)
		if err != nil || state.Groups[1].EffectiveStatus() != checkout.GroupReturned {
			t.Fatalf("результат отмены: %v, %v", state, err)
		}
	} else {
		f.calls.assert(t, "paid-cancellation-read", nil)
	}
}

func assertPaidCancellationReadError(t *testing.T, got, want error) {
	t.Helper()
	var expected *pgconn.PgError
	if errors.As(want, &expected) {
		var actual *pgconn.PgError
		if !errors.As(got, &actual) || actual.Code != expected.Code {
			t.Errorf("ожидалась ошибка PostgreSQL %s, получено %v", expected.Code, got)
		}
		return
	}
	if !errors.Is(got, want) {
		t.Errorf("ошибка отмены: получено %v, ожидалось %v", got, want)
	}
}

func (f buyerActionFixture) paidCancellationTask(t *testing.T) ports.Task {
	t.Helper()
	state, err := f.service.Get(context.Background(), buyerA, f.id)
	if err != nil || state.Groups[1].EffectiveStatus() != checkout.GroupPaid {
		t.Fatalf("заказ магазина должен быть оплачен: %v, %v", state, err)
	}
	payload, err := json.Marshal(map[string]string{
		"BuyerID":     string(buyerA),
		"CheckoutID":  string(f.id),
		"PaidOrderID": state.Groups[1].OrderID,
	})
	if err != nil {
		t.Fatal(err)
	}
	return ports.Task{
		Kind:     appcheckout.TaskCancelOrder,
		TenantID: "t2",
		Payload:  payload,
	}
}

func advanceUnpaidCancellation(t *testing.T, f buyerActionFixture) {
	t.Helper()
	ctx := context.Background()
	err := f.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		purchase, err := tx.Checkouts().GetForUpdate(ctx, f.id)
		if err != nil {
			return err
		}
		changed, err := purchase.BeginCancellationAttempt("t1", f.clock.Now())
		if err != nil {
			return err
		}
		if !changed {
			return errors.New("отмена неоплаченного заказа должна сменить версию")
		}
		return tx.Checkouts().Update(ctx, purchase)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func removePaidCancellationGroups(t *testing.T, f buyerActionFixture) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), deleteCheckoutGroups, string(f.id)); err != nil {
		t.Fatal(err)
	}
}

func hidePaidCancellationGroups(t *testing.T, f buyerActionFixture) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), hideCheckoutGroups); err != nil {
		t.Fatal(err)
	}
}

// TraceQueryStart меняет состояние базы перед первым чтением групп через отдельное соединение.
func (trace *paidCancellationReadTrace) TraceQueryStart(
	ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryStartData,
) context.Context {
	if trace.beforeGroups != nil && strings.Contains(data.SQL, "FROM unnest($1::uuid[], $2::bigint[])") {
		hook := trace.beforeGroups
		trace.beforeGroups = nil
		hook()
	}
	return trace.checkoutQueryCounter.TraceQueryStart(ctx, conn, data)
}

func newBuyerActionFixture(t *testing.T) buyerActionFixture {
	t.Helper()
	counter := &checkoutQueryCounter{}
	traced := tracedSQLPool(t, testPool(t), counter)
	uow := postgres.NewUnitOfWork(traced)
	seedBuyer(t, uow, buyerA, "79251234567")
	clock, platform := fake.NewClock(at(0)), fake.NewPlatform()
	platform.OrderNow = clock.Now()
	calls := &shopCallCounter{counts: make(map[string]int)}
	platform.CallHook = calls.record
	lines := seedBuyerActionLines(t, uow, platform)
	c := newBuyerActionCheckout(t, clock, lines)
	saveBuyerActionCheckout(t, uow, c)
	service := appcheckout.NewService(
		uow,
		platform,
		nil,
		nil,
		&fake.IDs{},
		clock,
		appcheckout.Config{
			PaymentStub: true,
		},
	)
	return buyerActionFixture{
		pool:     traced,
		uow:      uow,
		sql:      counter,
		calls:    calls,
		clock:    clock,
		platform: platform,
		service:  service,
		id:       c.ID(),
	}
}

func seedBuyerActionLines(t *testing.T, uow *postgres.UnitOfWork, platform *fake.Platform) []checkout.Line {
	t.Helper()
	lines := []checkout.Line{}
	for _, tenant := range []ids.TenantID{"t1", "t2"} {
		seedRecommendationProducts(t, uow, tenant, 1)
		lines = append(
			lines,
			checkout.Line{
				Offer:    ids.OfferID{Tenant: tenant, Product: "p1"},
				Name:     "Товар",
				Quantity: 1,
				Price:    money.FromKopecks(10000),
			},
		)
		platform.SetItem(
			tenant,
			ports.ItemCheck{
				ProductID: "p1",
				Exists:    true,
				Available: 1,
				Price:     money.FromKopecks(10000),
			},
		)
	}
	return lines
}

func newBuyerActionCheckout(t *testing.T, clock *fake.Clock, lines []checkout.Line) *checkout.Checkout {
	t.Helper()
	c, err := checkout.New(
		"10000000-0000-4000-8000-000000000001",
		buyerA,
		"sql-buyer-actions",
		lines,
		clock.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}
	err = c.SelectDelivery(
		checkout.Selection{
			Carrier:         "cdek",
			PickupPointCode: "P1",
			City:            "Город",
			RegionCode:      "RU-MOW",
		},
		map[ids.TenantID]delivery.Quote{
			"t1": {Status: delivery.QuoteAvailable, ExpiresAt: clock.Now().Add(time.Hour)},
			"t2": {Status: delivery.QuoteAvailable, ExpiresAt: clock.Now().Add(time.Hour)},
		},
		clock.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func saveBuyerActionCheckout(t *testing.T, uow *postgres.UnitOfWork, c *checkout.Checkout) {
	t.Helper()
	ctx := context.Background()
	if err := uow.Do(
		ctx,
		func(ctx context.Context, tx ports.Tx) error {
			return tx.Checkouts().Add(ctx, c)
		},
	); err != nil {
		t.Fatal(err)
	}
}

func (f buyerActionFixture) resetCounters() {
	f.sql.reset()
	f.calls.reset()
}

func (f buyerActionFixture) confirm(ctx context.Context, t *testing.T) {
	t.Helper()
	f.resetCounters()
	confirmed, err := f.service.Confirm(ctx, buyerA, f.id)
	if err != nil || confirmed.Status != checkout.StatusConfirmed {
		t.Fatal(confirmed, err)
	}
	f.sql.assert(t, "confirm", map[string]int{"BEGIN": 4, "COMMIT": 4, "SELECT": 7, "UPDATE": 2})
	f.calls.assert(t, "confirm", map[string]int{"price_group": 2})
}

func (f buyerActionFixture) prepareOrders(ctx context.Context, t *testing.T) {
	t.Helper()
	if err := f.uow.Do(
		ctx,
		func(ctx context.Context, tx ports.Tx) error {
			current, err := tx.Checkouts().Get(ctx, f.id)
			if err != nil {
				return err
			}
			if _, err := current.BeginOrders(
				checkout.Contact{
					Name:  "Покупатель",
					Phone: "79251234567",
				},
				f.clock.Now(),
			); err != nil {
				return err
			}
			if err := f.attachSellerOrders(ctx, current); err != nil {
				return err
			}
			if _, err := current.MarkCartConsumed(f.clock.Now()); err != nil {
				return err
			}
			return tx.Checkouts().Update(ctx, current)
		},
	); err != nil {
		t.Fatal(err)
	}
}

func (f buyerActionFixture) attachSellerOrders(ctx context.Context, current *checkout.Checkout) error {
	for _, group := range current.Groups() {
		order, err := f.platform.CreateOrder(
			ctx,
			group.TenantID,
			ports.CreateOrderRequest{
				PaymentDueAt:       group.ExpiresAt,
				Carrier:            string(current.Delivery().Carrier),
				PickupPointCode:    current.Delivery().PickupPointCode,
				ExternalCheckoutID: group.ExternalCheckoutID,
				GroupID:            group.TenantID,
				Items:              []ports.OrderItem{{ProductID: "p1", Quantity: 1, Price: group.Goods}},
			},
		)
		if err != nil {
			return err
		}
		if _, err := current.AttachOrder(group.TenantID, order, f.clock.Now()); err != nil {
			return err
		}
	}
	return nil
}

func (f buyerActionFixture) readAndPay(ctx context.Context, t *testing.T) {
	t.Helper()
	f.resetCounters()
	if _, err := f.service.Get(ctx, buyerA, f.id); err != nil {
		t.Fatal(err)
	}
	f.sql.assert(t, "get", map[string]int{"BEGIN": 2, "COMMIT": 2, "SELECT": 3})
	f.calls.assert(t, "get", nil)
	f.resetCounters()
	if _, err := f.service.Pay(ctx, buyerA, f.id); err != nil {
		t.Fatal(err)
	}
	f.sql.assert(t, "pay-open", map[string]int{"BEGIN": 3, "COMMIT": 3, "SELECT": 5, "UPDATE": 2})
	f.calls.assert(t, "pay-open", map[string]int{"payment_hold": 2})
	f.resetCounters()
	removed, err := f.service.RemoveGroup(ctx, buyerA, f.id, "t1")
	if err != nil || !removed.Groups[0].Excluded() || removed.Total.Kopecks() != 10000 {
		t.Fatal(removed, err)
	}
	f.sql.assert(t, "remove", map[string]int{"BEGIN": 1, "COMMIT": 1, "INSERT": 2, "SELECT": 3, "UPDATE": 2, "WITH": 1})
	f.calls.assert(t, "remove", nil)
	if _, err := f.service.Confirm(ctx, buyerA, f.id); err != nil {
		t.Fatal(err)
	}
	contact := checkout.Contact{
		Name:  "Покупатель",
		Phone: "79251234567",
	}
	if _, err := f.service.CreateOrders(ctx, buyerA, f.id, contact); err != nil {
		t.Fatal(err)
	}
	f.resetCounters()
	if err := f.service.ConfirmPayment(ctx, buyerA, f.id); err != nil {
		t.Fatal(err)
	}
	// Возвраты 3б сохраняют платёж и долю двумя INSERT, затем подтверждают долю через WITH.
	f.sql.assert(
		t,
		"pay-confirm-one-shop",
		map[string]int{"BEGIN": 4, "COMMIT": 4, "INSERT": 2, "SELECT": 7, "UPDATE": 4, "WITH": 1},
	)
	f.calls.assert(t, "pay-confirm-one-shop", map[string]int{"stub_payment": 1})
}

func (f buyerActionFixture) cancelPaidUnconfirmed(ctx context.Context, t *testing.T) {
	t.Helper()
	f.platform.Fail("t2", context.DeadlineExceeded)
	f.resetCounters()
	if _, err := f.service.CancelPaidOrder(ctx, buyerA, f.id, "t2"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("отказ магазина должен оставить задачу", err)
	}
	f.sql.assert(t, "cancel-paid-unconfirmed", map[string]int{"BEGIN": 2, "COMMIT": 2, "INSERT": 1, "SELECT": 2})
	f.calls.assert(t, "cancel-paid-unconfirmed", map[string]int{"cancel_paid_order": 1})
	paid, err := f.service.Get(ctx, buyerA, f.id)
	if err != nil || paid.Groups[1].EffectiveStatus() != checkout.GroupPaid {
		t.Fatal("отмена без подтверждения не меняет оплаченный заказ", paid, err)
	}
}

func (f buyerActionFixture) runCancellationExecutor(ctx context.Context, t *testing.T) {
	t.Helper()
	f.platform.Fail("t2", nil)
	f.clock.Advance(time.Minute)
	queue := postgres.NewTaskQueue(core.Single(f.pool))
	executor := appcheckout.NewExecutor(queue, f.clock, f.service, nil, 3)
	f.resetCounters()
	claimed, _, err := executor.Refill(ctx, appcheckout.TaskCancelOrder)
	if err != nil || claimed == 0 {
		t.Fatal("ожидалась задача оплаченного заказа", claimed, err)
	}
	for range claimed {
		result := <-executor.Results()
		if result.Err != nil {
			t.Error(result)
		}
	}
	executor.Wait()
	f.sql.log(t, "cancel-executor")
	f.calls.snapshot(t, "cancel-executor")
	cancelled, err := f.service.Get(ctx, buyerA, f.id)
	if err != nil || cancelled.Groups[1].EffectiveStatus() != checkout.GroupReturned {
		t.Fatal("повтор должен записать подтверждение магазина", cancelled, err)
	}
}

func (c *shopCallCounter) record(ctx context.Context, operation string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.counts[operation]++
	return ctx.Err()
}

func (c *shopCallCounter) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.counts)
}

func (c *shopCallCounter) snapshot(t *testing.T, action string) map[string]int {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	t.Logf("HTTP магазина (порт) %s: %v", action, c.counts)
	return maps.Clone(c.counts)
}
func (c *shopCallCounter) assert(t *testing.T, action string, want map[string]int) {
	t.Helper()
	if got := c.snapshot(t, action); !maps.Equal(got, want) {
		t.Errorf("HTTP %s: получено %v, ожидалось %v", action, got, want)
	}
}
