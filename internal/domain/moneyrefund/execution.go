package moneyrefund

import (
	"strconv"
	"time"
)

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

func (o *Operation) queue(calculation Calculation) {
	o.Calculation = &calculation
	if calculation.Amount.IsZero() {
		o.State = NotRequired
		o.deferWork("", "", nil)
		return
	}
	o.deferWork(Queued, "", nil)
}

func (o *Operation) markBasisConflict() {
	if o.State == Pending {
		o.deferWork(Reconciling, BasisConflict, nil)
	} else {
		o.Failure = BasisConflict
	}
}

func (o *Operation) applyCash(observation CashObservation) {
	result, next := observation.Result, observation.NextCheckAt
	if result.State == Unknown {
		o.deferWork(Processing, "", &next)
		return
	}
	if !observation.Matches {
		o.deferWork(Reconciling, ReviewRequired, nil)
		return
	}

	o.ReceiptStatus = result.ReceiptStatus
	switch result.State {
	case Processing:
		o.deferWork(Processing, "", &next)
	case Succeeded:
		at := result.At.UTC()
		o.SucceededAt = &at
		o.finalize(Succeeded)
	case Failed:
		o.Failure = ProviderDeclined
		o.finalize(Failed)
	default:
		o.deferWork(Reconciling, ReviewRequired, nil)
	}
}

func (o *Operation) finalize(state string) {
	o.State, o.Stage, o.NextCheckAt = state, "", nil
}

func (o *Operation) retry() {
	o.State, o.Stage, o.Failure, o.ReceiptStatus = Pending, Queued, "", ""
}
