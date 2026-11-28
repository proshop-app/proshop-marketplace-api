// Package promotion содержит правила платного продвижения товаров.
package promotion

import (
	"strings"
	"time"
)

// Decide проверяет переход и фиксирует решение без повторного изменения состояния.
func (c *Campaign) Decide(action Action, note, erid string, payment Payment, now time.Time) (bool, error) {
	next := c.state.Status
	switch action {
	case Submit:
		if next == Review {
			return false, nil
		}
		if next != Draft {
			return false, ErrConflict
		}
		if err := c.state.Marking.Validate(true); err != nil {
			return false, err
		}
		next = Review
	case Approve:
		if next == Approved {
			return false, nil
		}
		if next != Review {
			return false, ErrConflict
		}
		if err := c.state.Marking.Validate(true); err != nil {
			return false, err
		}
		if strings.TrimSpace(erid) == "" {
			return false, ErrERIDRequired
		}
		c.state.Marking.ERID = strings.TrimSpace(erid)
		next = Approved
	case Reject:
		if next == Rejected {
			return false, nil
		}
		if next != Review {
			return false, ErrConflict
		}
		if strings.TrimSpace(note) == "" {
			return false, ErrInvalid
		}
		c.state.RejectionReason = strings.TrimSpace(note)
		next = Rejected
	case Revise:
		if next == Draft {
			return false, nil
		}
		if next != Rejected {
			return false, ErrConflict
		}
		c.state.RejectionReason = ""
		next = Draft
	case Pay, Refund:
		changed, err := c.applyPaymentDecision(action, payment)
		if !changed || err != nil {
			return false, err
		}
	case Stop:
		if next == Stopped {
			return false, nil
		}
		if next != Review && next != Approved && next != Active {
			return false, ErrConflict
		}
		next = Stopped
	case Finish:
		if next == Finished {
			return false, nil
		}
		if next != Active || now.Format(time.DateOnly) <= c.state.Period.To {
			return false, ErrConflict
		}
		next = Finished
	default:
		return false, ErrActionUnsupported
	}
	c.state.Status = next
	c.changed(now)
	return true, nil
}

func (c *Campaign) applyPaymentDecision(action Action, payment Payment) (bool, error) {
	next := c.state.Status
	if action == Refund {
		if next != Stopped && next != Finished {
			return false, ErrConflict
		}
		r := payment.Refund
		if r.Amount.Kopecks() <= 0 || r.Amount.Kopecks() > c.state.Payment.Amount.Kopecks() {
			return false, ErrInvalid
		}
		if _, err := time.Parse(time.DateOnly, r.On); err != nil {
			return false, ErrInvalid
		}
		if r == c.state.Payment.Refund {
			return false, nil
		}
		c.state.Payment.Refund = r
		return true, nil
	}
	if next != Review && next != Approved && next != Active {
		return false, ErrConflict
	}
	if payment.Amount.Kopecks() <= 0 || payment.Refund != (RefundRecord{}) {
		return false, ErrInvalid
	}
	if _, err := time.Parse(time.DateOnly, payment.PaidOn); err != nil {
		return false, ErrInvalid
	}
	payment.Status = Paid
	if payment == c.state.Payment {
		return false, nil
	}
	c.state.Payment = payment
	return true, nil
}
