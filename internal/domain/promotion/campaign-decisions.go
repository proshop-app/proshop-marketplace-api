package promotion

import (
	"strings"
	"time"
)

// Decide проверяет переход и фиксирует решение без повторного изменения состояния.
func (c *Campaign) Decide(action Action, ruling Ruling, now time.Time) (bool, error) {
	var next Status
	var transit func(Ruling, time.Time) error
	switch action {
	case Submit:
		next, transit = Review, c.submit
	case Approve:
		next, transit = Approved, c.approve
	case Reject:
		next, transit = Rejected, c.reject
	case Revise:
		next, transit = Draft, c.revise
	case Stop:
		next, transit = Stopped, c.stop
	case Finish:
		next, transit = Finished, c.finish
	default:
		return false, ErrActionUnsupported
	}
	if c.state.Status == next {
		return false, nil
	}
	if err := transit(ruling, now); err != nil {
		return false, err
	}
	c.state.Status = next
	c.changed(now)
	return true, nil
}

func (c *Campaign) submit(ruling Ruling, _ time.Time) error {
	if c.state.Status != Draft {
		return ErrConflict
	}
	if err := c.state.Marking.Validate(true); err != nil {
		return err
	}
	return c.reserve(ruling.Hold)
}

func (c *Campaign) approve(ruling Ruling, now time.Time) error {
	if c.state.Status != Review {
		return ErrConflict
	}
	if err := c.state.Marking.Validate(true); err != nil {
		return err
	}
	erid := strings.TrimSpace(ruling.ERID)
	if erid == "" {
		return ErrERIDRequired
	}
	// Списывается вся сумма, поэтому начавшийся период одобрить нельзя.
	if now.Format(time.DateOnly) > c.state.Period.From {
		return ErrPeriodStarted
	}
	if c.state.Payment.Status != Held {
		return ErrPaymentNotHeld
	}
	c.state.Marking.ERID = erid
	c.state.Payment.Status = Charging
	return nil
}

func (c *Campaign) reject(ruling Ruling, _ time.Time) error {
	if c.state.Status != Review {
		return ErrConflict
	}
	reason := strings.TrimSpace(ruling.Note)
	if reason == "" {
		return ErrInvalid
	}
	c.state.RejectionReason = reason
	c.release()
	return nil
}

func (c *Campaign) revise(Ruling, time.Time) error {
	if c.state.Status != Rejected {
		return ErrConflict
	}
	if c.state.Payment.Unsettled() {
		return ErrPaymentUnsettled
	}
	c.state.RejectionReason = ""
	c.state.Payment = Payment{Status: Pending}
	return nil
}

func (c *Campaign) stop(ruling Ruling, now time.Time) error {
	switch c.state.Status {
	case Review:
		c.release()
		return nil
	case Approved, Active:
		if !ruling.RefundUnused {
			return nil
		}
		return c.refundUnused(now)
	default:
		return ErrConflict
	}
}

func (c *Campaign) finish(_ Ruling, now time.Time) error {
	if c.state.Status != Active || now.Format(time.DateOnly) <= c.state.Period.To {
		return ErrConflict
	}
	return nil
}
