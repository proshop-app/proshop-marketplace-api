package moneyrefund

import "time"

// Transition согласует обязательство по возврату с резервом и сводкой оплаченной доли.
type Transition struct {
	share     *Share
	operation *Operation
}

// CashObservation связывает ответ кассы с результатом сверки попытки и сроком следующей проверки.
type CashObservation struct {
	Result      CashResult
	Matches     bool
	NextCheckAt time.Time
}

// NewTransition связывает прочитанные в одной транзакции долю и операцию.
func NewTransition(share *Share, operation *Operation) Transition {
	return Transition{share: share, operation: operation}
}

// AwaitPayment занимает сумму подтверждённой доли или фиксирует причину ожидания.
func (t Transition) AwaitPayment(now time.Time, wait time.Duration) bool {
	s, o := t.share, t.operation
	switch {
	case s.Blocked:
		return o.deferWork(Reconciling, BasisConflict, nil)
	case s.Payment == nil:
		return o.deferWork(Reconciling, PaymentUnavailable, nil)
	case s.Payment.Address != o.Fact.Address:
		return t.block()
	case s.Confirmed:
		if err := t.Reserve(); err != nil {
			return t.block()
		}
		return true
	}

	until := o.CreatedAt.Add(wait)
	if !now.Before(until) {
		return o.deferWork(Reconciling, PaymentUnconfirmed, nil)
	}
	return o.deferWork(CheckingPayment, "", &until)
}

// Reserve закрепляет диапазоны единиц и доставку за одним обязательством.
func (t Transition) Reserve() error {
	calculation, err := t.share.reserve(t.operation.Fact)
	if err != nil {
		return err
	}
	t.operation.queue(calculation)
	return nil
}

// ResolveRepeatedFact блокирует расчёты доли при изменении уже принятого основания.
func (t Transition) ResolveRepeatedFact(digest string) bool {
	o := t.operation
	if o.Digest == digest || o.Failure == BasisConflict {
		return false
	}
	return t.block()
}

func (t Transition) block() bool {
	t.share.Blocked = true
	t.operation.markBasisConflict()
	return true
}

// ApplyCash снимает резерв по сверённому окончательному ответу и обновляет операцию.
func (t Transition) ApplyCash(observation CashObservation) error {
	state := observation.Result.State
	if observation.Matches && (state == Succeeded || state == Failed) {
		calculation := t.operation.Calculation
		if calculation == nil {
			return ErrConflict
		}
		if err := t.share.settle(calculation.Amount, state); err != nil {
			return err
		}
	}
	t.operation.applyCash(observation)
	return nil
}

// Retry повторно резервирует ту же сумму в прежнем обязательстве.
func (t Transition) Retry() error {
	o := t.operation
	if !o.CanRetry(*t.share) || o.Calculation == nil {
		return ErrConflict
	}
	if err := t.share.reserveAmount(o.Calculation.Amount); err != nil {
		return err
	}
	o.retry()
	return nil
}

// UpdateProjection поднимает версии и переносит вклад операции без чтения других операций.
func (t Transition) UpdateProjection(before Operation, now time.Time) error {
	t.operation.advance(now)
	return t.share.updateSummary(before, *t.operation)
}
