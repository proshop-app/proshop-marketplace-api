package promotion

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// PaymentStatus — где сейчас деньги заявки. Промежуточные статусы хранят намерение: счёт
// живёт в другом сервисе, и до его ответа заявка знает, что осталось сделать.
type PaymentStatus string

// Статусы денег заявки на лицевом счёте.
const (
	// Pending — заявка денег ещё не занимала.
	Pending PaymentStatus = "pending"
	// Insufficient — на отправку не хватило денег, заявка вернулась в черновик.
	Insufficient PaymentStatus = "insufficient"
	Reserving    PaymentStatus = "reserving"
	Held         PaymentStatus = "held"
	Charging     PaymentStatus = "charging"
	Paid         PaymentStatus = "paid"
	Releasing    PaymentStatus = "releasing"
	Released     PaymentStatus = "released"
	Refunding    PaymentStatus = "refunding"
	Refunded     PaymentStatus = "refunded"
)

// Payment хранит деньги заявки: заморозку на счёте, списание и возврат.
type Payment struct {
	Status PaymentStatus
	// Hold — ссылка заморозки; у каждой отправки своя.
	Hold   ids.UUID
	Amount money.Money
	PaidOn string
	// Refund — сколько возвращается за недели, которые не показывались.
	Refund money.Money
}

// Unsettled — счёт ещё не подтвердил последнее решение.
func (p Payment) Unsettled() bool {
	switch p.Status {
	case Reserving, Charging, Releasing, Refunding:
		return true
	default:
		return false
	}
}

// SettlePayment отмечает, что счёт выполнил намерение заявки.
func (c *Campaign) SettlePayment(now time.Time) bool {
	payment := &c.state.Payment
	switch payment.Status {
	case Reserving:
		payment.Status = Held
	case Charging:
		c.charged(now)
		payment.Status = Paid
	case Releasing:
		payment.Status = Released
	case Refunding:
		c.charged(now)
		payment.Status = Refunded
	default:
		return false
	}
	c.changed(now)
	return true
}

// DeclinePayment возвращает заявку в черновик: счёт денег не заморозил, место освобождается.
func (c *Campaign) DeclinePayment(reason PaymentStatus, now time.Time) bool {
	if c.state.Status != Review || c.state.Payment.Status != Reserving {
		return false
	}
	c.state.Status = Draft
	c.state.Payment = Payment{Status: reason}
	c.changed(now)
	return true
}

func (c *Campaign) charged(now time.Time) {
	if c.state.Payment.PaidOn == "" {
		c.state.Payment.PaidOn = now.Format(time.DateOnly)
		c.state.Payment.Amount = c.state.Price
	}
}

func (c *Campaign) reserve(hold ids.UUID) error {
	if hold == "" {
		return ErrInvalid
	}
	c.state.Payment = Payment{Status: Reserving, Hold: hold}
	return nil
}

func (c *Campaign) release() {
	if status := c.state.Payment.Status; status == Reserving || status == Held {
		c.state.Payment.Status = Releasing
	}
}

// refundUnused возвращает недели, которые ещё не начались. Незапущенная заявка возвращается целиком.
func (c *Campaign) refundUnused(now time.Time) error {
	if status := c.state.Payment.Status; status != Charging && status != Paid {
		return nil
	}
	weeks, err := c.state.Period.Weeks(now.Location())
	if err != nil {
		return err
	}
	unused := 0
	for _, monday := range weeks {
		if c.state.Status == Approved || monday > now.Format(time.DateOnly) {
			unused++
		}
	}
	if unused == 0 {
		return nil
	}
	refund, err := c.state.Price.MulRatio(int64(unused), int64(len(weeks)))
	if err != nil {
		return err
	}
	c.state.Payment.Refund = refund
	c.state.Payment.Status = Refunding
	return nil
}
