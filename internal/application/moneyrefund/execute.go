package moneyrefund

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	providerTimeout  = 3 * time.Second
	providerCheck    = 15 * time.Second
	maxProviderCheck = 5 * time.Minute
	safeReplayWindow = 24 * time.Hour
)

// Execute выполняет один шаг выплаты вне транзакции хранения.
func (s *Service) Execute(ctx context.Context, task ports.Task) error {
	id, err := refundTaskID(task.Payload)
	if err != nil {
		return moneyrefund.ErrBasis.Wrap(err)
	}
	work, err := s.begin(ctx, id, task.TenantID)
	if err != nil || work.Attempt.Key == "" {
		return err
	}
	result := s.callCash(ctx, work.Attempt)
	return s.finish(ctx, work, result)
}

func (s *Service) begin(ctx context.Context, id ids.UUID, tenant ids.TenantID) (ports.RefundWork, error) {
	var work ports.RefundWork
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		current, err := tx.MoneyRefunds().ForOperation(ctx, id)
		if errors.Is(err, moneyrefund.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		o := current.Operation
		if o.Fact.TenantID != tenant || o.State != moneyrefund.Pending {
			return nil
		}
		now := s.clock.Now().UTC()
		if o.NextCheckAt != nil && now.Before(*o.NextCheckAt) && !paymentReady(current) {
			return nil
		}
		return s.startWork(ctx, tx, current, &work, now)
	})
	return work, err
}

func (s *Service) startWork(
	ctx context.Context, tx ports.Tx, current ports.RefundWork, started *ports.RefundWork, now time.Time,
) error {
	o := current.Operation
	switch o.Stage {
	case moneyrefund.Reconciling:
		if !paymentReady(current) {
			return nil
		}
		fallthrough
	case moneyrefund.CheckingPayment:
		reserve(&current.Share, &o, now)
		return saveTransition(ctx, tx, current.Share, current.Operation, o, now)
	case moneyrefund.Queued, moneyrefund.Sending, moneyrefund.Processing:
	default:
		return nil
	}

	if current.Share.Blocked && current.Attempt.ProviderID == "" {
		o.Defer(moneyrefund.Reconciling, moneyrefund.BasisConflict, nil)
		return saveTransition(ctx, tx, current.Share, current.Operation, o, now)
	}
	if o.Stage == moneyrefund.Queued {
		attempt, err := newAttempt(current, now)
		if err != nil {
			return err
		}
		current.Attempt = attempt
		o.Attempt = attempt.Number
		if err := tx.MoneyRefunds().SaveAttempt(ctx, o.ID, attempt); err != nil {
			return err
		}
	}

	if current.Attempt.Key == "" {
		return moneyrefund.ErrConflict
	}
	if !now.Before(current.Attempt.StartedAt.Add(safeReplayWindow)) {
		o.Defer(moneyrefund.Reconciling, moneyrefund.ReviewRequired, nil)
		return saveTransition(ctx, tx, current.Share, current.Operation, o, now)
	}
	o.Defer(moneyrefund.Sending, "", nil)
	o.Version++
	if err := tx.MoneyRefunds().SaveOperation(ctx, o); err != nil {
		return err
	}
	current.Operation = o
	*started = current
	return nil
}

func paymentReady(work ports.RefundWork) bool {
	o := work.Operation
	waiting := o.Stage == moneyrefund.CheckingPayment || o.Failure == moneyrefund.PaymentUnconfirmed
	return work.Share.Confirmed && waiting
}

func newAttempt(work ports.RefundWork, now time.Time) (moneyrefund.Attempt, error) {
	o := work.Operation
	n := o.Attempt + 1
	key := string(o.ID) + ":" + strconv.Itoa(n)
	request := moneyrefund.CashRequest{
		Address:     o.Fact.Address,
		RefundID:    o.ID,
		AttemptKey:  key,
		Account:     moneyrefund.Test,
		Currency:    moneyrefund.RUB,
		Calculation: *o.Calculation,
		ShareAmount: work.Share.Payment.Amount,
	}
	digest, err := fingerprint(request)
	if err != nil {
		return moneyrefund.Attempt{}, err
	}
	return moneyrefund.Attempt{
		Number:    n,
		Key:       key,
		Digest:    digest,
		Request:   request,
		State:     moneyrefund.Sending,
		StartedAt: now,
	}, nil
}

func (s *Service) callCash(ctx context.Context, attempt moneyrefund.Attempt) moneyrefund.CashResult {
	ctx, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	var result moneyrefund.CashResult
	var err error
	if attempt.ProviderID == "" {
		result, err = s.cash.CreateShareRefund(ctx, attempt.Request)
	} else {
		result, err = s.cash.GetShareRefund(ctx, attempt.Request, attempt.ProviderID)
	}
	if errors.Is(err, moneyrefund.ErrConflict) {
		return moneyrefund.CashResult{State: moneyrefund.Reconciling}
	}
	if err != nil {
		return moneyrefund.CashResult{State: moneyrefund.Unknown}
	}
	return result
}

func (s *Service) finish(ctx context.Context, started ports.RefundWork, result moneyrefund.CashResult) error {
	return s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		work, err := tx.MoneyRefunds().ForOperation(ctx, started.Operation.ID)
		if err != nil {
			return err
		}
		before := work.Operation
		if before.Version != started.Operation.Version {
			return nil
		}
		now := s.clock.Now().UTC()
		next, err := applyCash(&work, result, now)
		if err != nil {
			return err
		}
		if err := tx.MoneyRefunds().SaveAttempt(ctx, next.ID, work.Attempt); err != nil {
			return err
		}
		return saveTransition(ctx, tx, work.Share, before, next, now)
	})
}

func applyCash(work *ports.RefundWork, result moneyrefund.CashResult, now time.Time) (moneyrefund.Operation, error) {
	o := work.Operation
	a := &work.Attempt
	a.Result, a.State, a.CheckedAt = result, result.State, &now
	if result.State == moneyrefund.Unknown {
		next := nextProviderCheck(now, a.StartedAt)
		o.Defer(moneyrefund.Processing, "", &next)
		return o, nil
	}
	if !result.Matches(a.Request) || (a.ProviderID != "" && result.ID != a.ProviderID) {
		o.Defer(moneyrefund.Reconciling, moneyrefund.ReviewRequired, nil)
		return o, nil
	}

	a.ProviderID = result.ID
	o.ReceiptStatus = result.ReceiptStatus
	switch result.State {
	case moneyrefund.Processing:
		next := nextProviderCheck(now, a.StartedAt)
		o.Defer(moneyrefund.Processing, "", &next)
	case moneyrefund.Succeeded:
		at := result.At.UTC()
		o.SucceededAt = &at
		err := work.Share.Finalize(&o, moneyrefund.Succeeded)
		return o, err
	case moneyrefund.Failed:
		o.Failure = moneyrefund.ProviderDeclined
		err := work.Share.Finalize(&o, moneyrefund.Failed)
		return o, err
	default:
		o.Defer(moneyrefund.Reconciling, moneyrefund.ReviewRequired, nil)
	}
	return o, nil
}

func nextProviderCheck(now, started time.Time) time.Time {
	delay := max(providerCheck, min(maxProviderCheck, now.Sub(started)/2))
	return now.Add(delay)
}

func refundTaskID(payload []byte) (ids.UUID, error) {
	id, err := strconv.Unquote(string(payload))
	if err != nil {
		return "", err
	}
	return ids.ParseUUID(id)
}
