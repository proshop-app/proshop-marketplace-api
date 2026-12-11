package moneyrefund

import (
	"strconv"
	"time"
)

// AwaitPayment занимает сумму подтверждённой доли или фиксирует причину ожидания.
func (s *Share) AwaitPayment(o *Operation, now time.Time, wait time.Duration) bool {
	switch {
	case s.Blocked:
		return o.deferWork(Reconciling, BasisConflict, nil)
	case s.Payment == nil:
		return o.deferWork(Reconciling, PaymentUnavailable, nil)
	case s.Payment.Address != o.Fact.Address:
		return s.block(o)
	case s.Confirmed:
		if err := s.Reserve(o); err != nil {
			return s.block(o)
		}
		return true
	}

	until := o.CreatedAt.Add(wait)
	if !now.Before(until) {
		return o.deferWork(Reconciling, PaymentUnconfirmed, nil)
	}
	return o.deferWork(CheckingPayment, "", &until)
}

// ResolveRepeatedFact блокирует расчёты доли при изменении уже принятого основания.
func (s *Share) ResolveRepeatedFact(o *Operation, digest string) bool {
	if o.Digest == digest || o.Failure == BasisConflict {
		return false
	}
	return s.block(o)
}

func (s *Share) block(o *Operation) bool {
	s.Blocked = true
	if o.State == Pending {
		o.deferWork(Reconciling, BasisConflict, nil)
	} else {
		o.Failure = BasisConflict
	}
	return true
}

// PaymentDue разрешает обработать срок ожидания или продолжить после подтверждения.
func (o Operation) PaymentDue(s Share, now time.Time) bool {
	if o.State != Pending {
		return false
	}
	switch o.Stage {
	case CheckingPayment:
		return s.Confirmed || o.NextCheckAt == nil || !now.Before(*o.NextCheckAt)
	case Reconciling:
		return s.Confirmed && o.Failure == PaymentUnconfirmed
	default:
		return false
	}
}

// DispatchDue проверяет состояние и срок перед отправкой или чтением в кассе.
func (o Operation) DispatchDue(now time.Time) bool {
	if o.State != Pending || (o.NextCheckAt != nil && now.Before(*o.NextCheckAt)) {
		return false
	}
	return o.Stage == Queued || o.Stage == Sending || o.Stage == Processing
}

// NeedsAttempt отличает новый резерв от повтора уже записанного запроса.
func (o Operation) NeedsAttempt() bool {
	return o.Stage == Queued
}

// StopSending переводит спорную или просроченную отправку на сверку.
func (o *Operation) StopSending(s Share, a Attempt, now time.Time, replayWindow time.Duration) bool {
	if s.Blocked && (o.NeedsAttempt() || a.ProviderID == "") {
		return o.deferWork(Reconciling, BasisConflict, nil)
	}
	if o.NeedsAttempt() || a.ProviderID != "" || a.Key == "" || now.Before(a.StartedAt.Add(replayWindow)) {
		return false
	}
	return o.deferWork(Reconciling, ReviewRequired, nil)
}

// NewAttempt собирает неизменяемый запрос по сохранённому расчёту.
func (o Operation) NewAttempt(s Share, now time.Time) (Attempt, error) {
	if !o.NeedsAttempt() || o.Calculation == nil || s.Payment == nil || !s.Confirmed {
		return Attempt{}, ErrConflict
	}
	n := o.Attempt + 1
	key := string(o.ID) + ":" + strconv.Itoa(n)
	return Attempt{
		Number: n,
		Key:    key,
		Request: CashRequest{
			Address:     o.Fact.Address,
			RefundID:    o.ID,
			AttemptKey:  key,
			Account:     Test,
			Currency:    RUB,
			Calculation: *o.Calculation,
			ShareAmount: s.Payment.Amount,
		},
		State:     Sending,
		StartedAt: now,
	}, nil
}

// MarkSending повышает версию владения результатом, включая повтор после истечения аренды.
func (o *Operation) MarkSending(a Attempt) error {
	if a.Key == "" {
		return ErrConflict
	}
	o.Attempt = a.Number
	o.deferWork(Sending, "", nil)
	o.Version++
	return nil
}

// ApplyCash сохраняет наблюдение о попытке и принимает только совпадающий результат.
func (s *Share) ApplyCash(o *Operation, a *Attempt, result CashResult, now, next time.Time) error {
	a.Result, a.State, a.CheckedAt = result, result.State, &now
	if result.State == Unknown {
		o.deferWork(Processing, "", &next)
		return nil
	}
	if !result.Matches(a.Request) || (a.ProviderID != "" && result.ID != a.ProviderID) {
		o.deferWork(Reconciling, ReviewRequired, nil)
		return nil
	}

	a.ProviderID = result.ID
	o.ReceiptStatus = result.ReceiptStatus
	switch result.State {
	case Processing:
		o.deferWork(Processing, "", &next)
	case Succeeded:
		at := result.At.UTC()
		o.SucceededAt = &at
		return s.Finalize(o, Succeeded)
	case Failed:
		o.Failure = ProviderDeclined
		return s.Finalize(o, Failed)
	default:
		o.deferWork(Reconciling, ReviewRequired, nil)
	}
	return nil
}
