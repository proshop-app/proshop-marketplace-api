package promotion_test

import (
	"errors"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func paymentState(t *testing.T, status promotion.Status, payment promotion.PaymentStatus) promotion.CampaignState {
	t.Helper()
	s := campaign(t).State()
	s.Status = status
	s.Period = promotion.Period{From: "2026-11-09", To: "2026-11-29"}
	s.Price = money.FromKopecks(2100)
	s.Payment = promotion.Payment{Status: payment, Hold: "h1"}
	return s
}

func TestStopDecidesMoney(t *testing.T) {
	unused := promotion.Ruling{RefundUnused: true}
	for name, test := range map[string]struct {
		status  promotion.Status
		payment promotion.PaymentStatus
		ruling  promotion.Ruling
		day     string
		want    promotion.PaymentStatus
		refund  int64
	}{
		"на проверке, деньги заморожены": {
			status:  promotion.Review,
			payment: promotion.Held,
			day:     "2026-11-06",
			want:    promotion.Releasing,
		},
		"на проверке, счёт ещё не ответил": {
			status:  promotion.Review,
			payment: promotion.Reserving,
			ruling:  unused,
			day:     "2026-11-06",
			want:    promotion.Releasing,
		},
		"магазин передумал": {
			status:  promotion.Approved,
			payment: promotion.Paid,
			day:     "2026-11-06",
			want:    promotion.Paid,
		},
		"не показывалась": {
			status:  promotion.Approved,
			payment: promotion.Paid,
			ruling:  unused,
			day:     "2026-11-09",
			want:    promotion.Refunding,
			refund:  2100,
		},
		"списание ещё идёт": {
			status:  promotion.Approved,
			payment: promotion.Charging,
			ruling:  unused,
			day:     "2026-11-06",
			want:    promotion.Refunding,
			refund:  2100,
		},
		"первая неделя идёт": {
			status:  promotion.Active,
			payment: promotion.Paid,
			ruling:  unused,
			day:     "2026-11-09",
			want:    promotion.Refunding,
			refund:  1400,
		},
		"вторая неделя идёт": {
			status:  promotion.Active,
			payment: promotion.Paid,
			ruling:  unused,
			day:     "2026-11-22",
			want:    promotion.Refunding,
			refund:  700,
		},
		"последняя неделя идёт": {
			status:  promotion.Active,
			payment: promotion.Paid,
			ruling:  unused,
			day:     "2026-11-23",
			want:    promotion.Paid,
		},
	} {
		t.Run(name, func(t *testing.T) {
			now, err := time.Parse(time.DateOnly, test.day)
			if err != nil {
				t.Fatal(err)
			}
			c := promotion.RestoreCampaign(paymentState(t, test.status, test.payment))
			changed, err := c.Decide(promotion.Stop, test.ruling, now)
			got := c.State().Payment
			if !changed || err != nil || got.Status != test.want || got.Refund.Kopecks() != test.refund {
				t.Fatal(changed, got, err)
			}
		})
	}
}

func TestSettleAndDecline(t *testing.T) {
	now := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	for from, want := range map[promotion.PaymentStatus]promotion.PaymentStatus{
		promotion.Reserving: promotion.Held,
		promotion.Charging:  promotion.Paid,
		promotion.Releasing: promotion.Released,
		promotion.Refunding: promotion.Refunded,
	} {
		c := promotion.RestoreCampaign(paymentState(t, promotion.Stopped, from))
		if !c.State().Payment.Unsettled() || !c.SettlePayment(now) || c.State().Payment.Status != want {
			t.Fatal(from, c.State().Payment)
		}
		if c.State().Payment.Unsettled() || c.SettlePayment(now) {
			t.Fatal("повтор расчёта меняет заявку", want)
		}
	}
	c := promotion.RestoreCampaign(paymentState(t, promotion.Review, promotion.Reserving))
	if !c.DeclinePayment(promotion.Insufficient, now) || c.State().Status != promotion.Draft ||
		c.State().Payment != (promotion.Payment{Status: promotion.Insufficient}) {
		t.Fatal(c.State())
	}
	if c.DeclinePayment(promotion.Insufficient, now) {
		t.Fatal("черновик отклонён повторно")
	}
}

func TestApproveAfterStartForbidden(t *testing.T) {
	c := promotion.RestoreCampaign(paymentState(t, promotion.Review, promotion.Held))
	late := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	_, err := c.Decide(promotion.Approve, promotion.Ruling{ERID: "erid"}, late)
	if !errors.Is(err, promotion.ErrPeriodStarted) || c.State().Payment.Status != promotion.Held {
		t.Fatal(c.State(), err)
	}
}
