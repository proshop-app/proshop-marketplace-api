package cart_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	appcart "github.com/proshop-app/proshop-marketplace/internal/application/cart"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
)

type failedAddRelease struct {
	ports.UnitOfWork
	cause error
	calls int
}

type addReleaseTx struct {
	ports.Tx
	release *failedAddRelease
}

type addReleaseRepository struct {
	cart.Repository
	release *failedAddRelease
}

func (r *failedAddRelease) Do(ctx context.Context, fn func(context.Context, ports.Tx) error) error {
	return r.UnitOfWork.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return fn(ctx, addReleaseTx{Tx: tx, release: r})
	})
}

func (tx addReleaseTx) Carts() cart.Repository {
	return addReleaseRepository{Repository: tx.Tx.Carts(), release: tx.release}
}

func (r addReleaseRepository) ReleaseAdd(context.Context, cart.AddOperation) error {
	r.release.calls++
	return r.release.cause
}

func TestFailedCleanupIsObservable(t *testing.T) {
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	e := setup(t)
	uow := &failedAddRelease{UnitOfWork: e.store, cause: errors.New("отказ снятия резерва корзины")}
	service := appcart.NewService(uow, e.platform, &fake.IDs{}, e.clock, time.Hour, "test-cart-key")
	key := service.NewAddKey(buyerID)
	e.platform.CallHook = func(context.Context, string) error { return errors.New("нет связи") }
	ctx := context.Background()
	_, err := service.AddOnce(ctx, buyerID, p1, 1, key)
	if !errors.Is(err, appcart.ErrSellerUnreachable) || uow.calls != 1 {
		t.Fatalf("ошибка добавления: %v, снятий резерва: %d", err, uow.calls)
	}
	if _, err := service.AddOnce(ctx, buyerID, p1, 1, key); !errors.Is(err, cart.ErrAddInProgress) {
		t.Fatalf("резерв остался за первой попыткой: %v", err)
	}
	if !strings.Contains(log.String(), uow.cause.Error()) {
		t.Fatalf("журнал снятия резерва: %s", &log)
	}
}

func TestCartAddKeyAcrossReplicas(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	second := appcart.NewService(e.store, e.platform, &fake.IDs{}, e.clock, time.Hour, "test-cart-key")
	key := e.service.NewAddKey(buyerID)
	attempts := 0
	e.platform.CallHook = func(ctx context.Context, operation string) error {
		attempts++
		if attempts == 1 {
			if _, err := second.AddOnce(ctx, buyerID, p1, 1, key); !errors.Is(err, cart.ErrAddInProgress) {
				t.Error(err)
			}
		}
		return nil
	}
	first, err := e.service.AddOnce(ctx, buyerID, p1, 1, key)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := second.AddOnce(ctx, buyerID, p1, 1, key)
	if err != nil || replay.Version != first.Version || replay.Lines[0].Quantity != 1 || attempts != 1 {
		t.Fatal(replay, attempts, err)
	}
	if _, err := second.AddOnce(ctx, buyerID, p2, 1, key); !errors.Is(err, cart.ErrAddKeyReused) {
		t.Fatal(err)
	}
	if _, err := second.AddOnce(ctx, "other-buyer", p1, 1, key); !errors.Is(err, cart.ErrAddKey) {
		t.Fatal(err)
	}
	e.clock.Advance(24 * time.Hour)
	if _, err := second.AddOnce(ctx, buyerID, p1, 1, key); !errors.Is(err, cart.ErrAddKey) || attempts != 1 {
		t.Fatal(attempts, err)
	}
}

func TestCartAddKeyCanRecoverAfterPricingFailure(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	key := e.service.NewAddKey(buyerID)
	e.platform.CallHook = func(context.Context, string) error { return errors.New("нет связи") }
	if _, err := e.service.AddOnce(ctx, buyerID, p1, 1, key); !errors.Is(err, appcart.ErrSellerUnreachable) {
		t.Fatal(err)
	}
	if _, ok := e.store.Cart(buyerID); ok {
		t.Fatal("неудачное добавление изменило корзину")
	}
	e.platform.CallHook = nil
	state, err := e.service.AddOnce(ctx, buyerID, p1, 1, key)
	if err != nil || len(state.Lines) != 1 || state.Lines[0].Quantity != 1 || len(e.platform.ItemCheckCalls()) != 1 {
		t.Fatal(state, err)
	}
}
