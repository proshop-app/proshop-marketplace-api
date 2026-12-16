package promotion_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	app "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

var (
	errConsole = errs.New(errs.Unavailable, "console.unavailable", "консоль недоступна")
	shop       = app.Access{TenantID: "t1", Actor: promotion.ActorTenant}
)

func (e environment) get(t *testing.T, id ids.UUID) promotion.CampaignState {
	t.Helper()
	c, err := e.service.Get(context.Background(), app.Access{}, id)
	if err != nil {
		t.Fatal(err)
	}
	return c.CampaignState
}

func (e environment) runPayment(t *testing.T, c promotion.CampaignState) error {
	t.Helper()
	task := ports.PromotionPaymentTask(c.TenantID, c.ID, e.clock.Now())
	payments := app.NewPayments(e.store, e.clock, app.PaymentsConfig{Account: e.account, Location: time.UTC})
	return payments.HandleTask(context.Background(), ports.Task{Kind: task.Kind, Payload: task.Payload})
}

func TestMoneyFollowsDecisions(t *testing.T) {
	e := setup()
	c := e.decide(t, e.create(t, "category_slot"), promotion.Submit)
	hold := e.account.HoldState(c.Payment.Hold)
	if c.Payment.Status != promotion.Held || e.account.Available() != 999_300 || hold.WeekPrice.Kopecks() != 700 ||
		hold.EndsOn != "2026-11-15" || hold.Description != "Реклама «»: категория, позиция 1" {
		t.Fatal(c.Payment, hold)
	}
	c = e.decide(t, c, promotion.Approve)
	if c.Payment.Status != promotion.Paid || !e.account.HoldState(c.Payment.Hold).Captured {
		t.Fatal(c.Payment)
	}
	c = e.decide(t, c, promotion.Stop)
	if c.Payment.Status != promotion.Refunded || c.Payment.Refund.Kopecks() != 700 ||
		e.account.Available() != 1_000_000 {
		t.Fatal(c.Payment, e.account.Available())
	}
}

func TestShopStopKeepsPayment(t *testing.T) {
	e := setup()
	c := e.decide(t, e.decide(t, e.create(t, "category_slot"), promotion.Submit), promotion.Approve)
	stopped, err := e.service.Decide(context.Background(), shop, c.ID, app.Command{
		Action:          promotion.Stop,
		ExpectedVersion: c.Version,
		RefundUnused:    true,
	})
	if err != nil || stopped.Payment.Status != promotion.Paid || e.account.Available() != 999_300 {
		t.Fatal(stopped.Payment, err)
	}
}

func TestInsufficientFundsReturnDraft(t *testing.T) {
	e := setup()
	ctx := context.Background()
	poor := fake.NewAdAccount(500)
	service := app.NewService(e.store, e.clock, &fake.IDs{}, e.index, app.Config{
		Location: time.UTC,
		Random:   fake.Random{},
		Payments: app.NewPayments(e.store, e.clock, app.PaymentsConfig{Account: poor, Location: time.UTC}),
	})
	c := e.create(t, "category_slot")
	_, err := service.Decide(ctx, shop, c.ID, app.Command{Action: promotion.Submit, ExpectedVersion: c.Version})
	var funds *promotion.FundsError
	if !errors.As(err, &funds) || funds.Missing.Kopecks() != 200 {
		t.Fatal(err)
	}
	got := e.get(t, c.ID)
	if got.Status != promotion.Draft || got.Payment.Status != promotion.Insufficient || poor.Available() != 500 {
		t.Fatal(got)
	}
	history, err := e.service.Decisions(ctx, shop, c.ID)
	if err != nil || len(history) != 2 || history[1].Action != promotion.Decline {
		t.Fatal(history, err)
	}
	// Место свободно, та же заявка отправляется после пополнения.
	if got = e.decide(t, got, promotion.Submit); got.Payment.Status != promotion.Held {
		t.Fatal(got.Payment)
	}
}

func TestPaymentTaskFinishesAfterOutage(t *testing.T) {
	e := setup()
	e.account.Failure = errConsole
	c := e.decide(t, e.create(t, "category_slot"), promotion.Submit)
	if c.Status != promotion.Review || c.Payment.Status != promotion.Reserving {
		t.Fatal(c)
	}
	if err := e.runPayment(t, c); !errors.Is(err, errConsole) {
		t.Fatal(err)
	}
	// Одобрить заявку без замороженных денег нельзя.
	_, err := e.service.Decide(context.Background(), app.Access{Actor: promotion.ActorOperator}, c.ID, app.Command{
		Action:          promotion.Approve,
		ExpectedVersion: c.Version,
		ERID:            "erid",
	})
	if !errors.Is(err, promotion.ErrPaymentNotHeld) {
		t.Fatal(err)
	}
	e.account.Failure = nil
	for range 2 {
		if err := e.runPayment(t, c); err != nil {
			t.Fatal(err)
		}
	}
	if c = e.get(t, c.ID); c.Payment.Status != promotion.Held || e.account.Available() != 999_300 {
		t.Fatal(c.Payment, e.account.Available())
	}
}

func TestSystemStopSettlesMoney(t *testing.T) {
	e := setup()
	c := e.decide(t, e.create(t, "category_slot"), promotion.Submit)
	e.clock.Advance(10 * 24 * time.Hour)
	if err := e.service.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	c = e.get(t, c.ID)
	if c.Status != promotion.Stopped || c.Payment.Status != promotion.Releasing {
		t.Fatal(c)
	}
	if err := e.runPayment(t, c); err != nil || e.account.Available() != 1_000_000 {
		t.Fatal(err, e.account.Available())
	}
}

func TestSubmitWithoutConsole(t *testing.T) {
	e := setup()
	config := app.Config{Location: time.UTC, Random: fake.Random{}}
	service := app.NewService(e.store, e.clock, &fake.IDs{}, e.index, config)
	c := e.create(t, "category_slot")
	_, err := service.Decide(context.Background(), shop, c.ID, app.Command{
		Action:          promotion.Submit,
		ExpectedVersion: c.Version,
	})
	if !errors.Is(err, promotion.ErrPaymentDisabled) || e.get(t, c.ID).Status != promotion.Draft {
		t.Fatal(err)
	}
}
