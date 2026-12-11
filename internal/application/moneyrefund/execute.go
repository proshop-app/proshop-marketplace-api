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
	work, ok, err := s.begin(ctx, id, task.TenantID)
	if err != nil || !ok {
		return err
	}
	result := s.callCash(ctx, work.Attempt)
	return s.finish(ctx, work, result)
}

func (s *Service) begin(ctx context.Context, id ids.UUID, tenant ids.TenantID) (ports.RefundWork, bool, error) {
	var work ports.RefundWork
	var ok bool
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		current, err := tx.MoneyRefunds().ForOperation(ctx, id)
		if errors.Is(err, moneyrefund.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if current.Operation.Fact.TenantID != tenant {
			return nil
		}
		work, ok, err = startWork(ctx, tx, current, s.clock.Now().UTC())
		return err
	})
	return work, ok && err == nil, err
}

func startWork(
	ctx context.Context, tx ports.Tx, work ports.RefundWork, now time.Time,
) (ports.RefundWork, bool, error) {
	before, next := work.Operation, work.Operation
	if next.PaymentDue(work.Share, now) {
		return ports.RefundWork{}, false, waitForPayment(ctx, tx, work, now)
	}
	if !next.DispatchDue(now) {
		return ports.RefundWork{}, false, nil
	}
	if next.StopSending(work.Share, work.Attempt, now, safeReplayWindow) {
		return ports.RefundWork{}, false, saveTransition(ctx, tx, work.Share, before, next, now)
	}
	started, err := saveSending(ctx, tx.MoneyRefunds(), work, now)
	return started, err == nil, err
}

func saveSending(
	ctx context.Context, store ports.MoneyRefundStore, work ports.RefundWork, now time.Time,
) (ports.RefundWork, error) {
	next := work.Operation
	if next.NeedsAttempt() {
		attempt, err := saveNewAttempt(ctx, store, work, now)
		if err != nil {
			return ports.RefundWork{}, err
		}
		work.Attempt = attempt
	}
	if err := next.MarkSending(work.Attempt); err != nil {
		return ports.RefundWork{}, err
	}
	if err := store.SaveOperation(ctx, next); err != nil {
		return ports.RefundWork{}, err
	}
	work.Operation = next
	return work, nil
}

func waitForPayment(ctx context.Context, tx ports.Tx, work ports.RefundWork, now time.Time) error {
	before, next := work.Operation, work.Operation
	if !moneyrefund.NewTransition(&work.Share, &next).AwaitPayment(now, paymentWait) {
		return nil
	}
	return saveTransition(ctx, tx, work.Share, before, next, now)
}

func saveNewAttempt(
	ctx context.Context, store ports.MoneyRefundStore, work ports.RefundWork, now time.Time,
) (moneyrefund.Attempt, error) {
	attempt, err := work.Operation.NewAttempt(work.Share, now)
	if err != nil {
		return attempt, err
	}
	attempt.Digest, err = fingerprint(attempt.Request)
	if err != nil {
		return attempt, err
	}
	return attempt, store.SaveAttempt(ctx, work.Operation.ID, attempt)
}

func (s *Service) callCash(ctx context.Context, attempt moneyrefund.Attempt) moneyrefund.CashResult {
	ctx, cancel := ports.WithTimeout(ctx, s.clock, providerTimeout)
	defer cancel()
	var result moneyrefund.CashResult
	var err error
	if attempt.ProviderID == "" {
		result, err = s.cash.CreateShareRefund(ctx, attempt.Request)
	} else {
		result, err = s.cash.GetShareRefund(ctx, attempt.Request, attempt.ProviderID)
	}
	outcome := cashOutcome(attempt, result, err)
	class := callErrorClass(err)
	if err == nil && outcome == ports.RefundCallConflict {
		class = "mismatched_result"
	}
	s.observer.RecordRefundCall(ctx, ports.RefundCall{
		TenantID:   attempt.Request.TenantID,
		RefundID:   attempt.Request.RefundID,
		Attempt:    attempt.Number,
		Channel:    ports.RefundCallCash,
		Outcome:    outcome,
		ErrorClass: class,
	})
	if err == nil {
		return result
	}
	state := moneyrefund.Unknown
	if outcome == ports.RefundCallConflict {
		state = moneyrefund.Reconciling
	}
	return moneyrefund.CashResult{State: state, LastError: callErrorText(err)}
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
		next := before
		matches := work.Attempt.Record(result, now)
		observation := moneyrefund.CashObservation{
			Result:      result,
			Matches:     matches,
			NextCheckAt: nextProviderCheck(now, work.Attempt.StartedAt),
		}
		if err := moneyrefund.NewTransition(&work.Share, &next).ApplyCash(observation); err != nil {
			return err
		}
		if err := tx.MoneyRefunds().SaveAttempt(ctx, next.ID, work.Attempt); err != nil {
			return err
		}
		return saveTransition(ctx, tx, work.Share, before, next, now)
	})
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
