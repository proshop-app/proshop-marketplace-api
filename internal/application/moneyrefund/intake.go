// Package moneyrefund выполняет возвраты по подтверждённым долям площадки.
package moneyrefund

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
)

// Виды задач денежного outbox и срок ожидания подтверждения оплаты.
const (
	TaskExecute    = ports.TaskExecuteMoneyRefund
	TaskProjection = ports.TaskProjectMoneyRefund
	paymentWait    = 15 * time.Minute
)

// Service фиксирует основания, исполняет выплаты и передаёт их состояния.
type Service struct {
	uow    ports.UnitOfWork
	clock  ports.Clock
	ids    ports.IDs
	cash   ports.RefundCash
	seller ports.SellerRefundProjection
	reader ports.RefundReader
}

// NewService подключает транзакции, кассу и канал доставки проекции.
func NewService(
	uow ports.UnitOfWork,
	clock ports.Clock,
	ids ports.IDs,
	cash ports.RefundCash,
	seller ports.SellerRefundProjection,
	reader ports.RefundReader,
) *Service {
	return &Service{
		uow:    uow,
		clock:  clock,
		ids:    ids,
		cash:   cash,
		seller: seller,
		reader: reader,
	}
}

// ApplyFact сохраняет невыкуп и его денежное обязательство одной транзакцией.
func (s *Service) ApplyFact(ctx context.Context, eventID string, fact moneyrefund.Fact) error {
	return s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		digest, err := s.MarkFact(ctx, tx, eventID, fact)
		if err != nil || digest == "" {
			return err
		}
		return s.Admit(ctx, tx, fact, moneyrefund.Source{EventID: eventID}, digest)
	})
}

// MarkFact отмечает доставку и проверяет неизменность входа при повторе.
func (s *Service) MarkFact(ctx context.Context, tx ports.Tx, id string, fact moneyrefund.Fact) (string, error) {
	digest, err := fingerprint(fact)
	if err != nil {
		return "", err
	}
	previous, fresh, err := tx.MoneyRefunds().MarkFact(ctx, id, digest, s.clock.Now())
	if err != nil {
		return "", err
	}
	if fresh {
		return digest, nil
	}
	if previous != digest {
		return "", moneyrefund.ErrBasis
	}
	return "", nil
}

// Admit разбирает денежное основание в транзакции обработчика факта.
func (s *Service) Admit(
	ctx context.Context, tx ports.Tx, fact moneyrefund.Fact, source moneyrefund.Source, digest string,
) error {
	store := tx.MoneyRefunds()
	addressed, err := store.MatchesOrder(ctx, fact.Address)
	if err != nil {
		return err
	}
	if !addressed {
		return moneyrefund.ErrBasis.WithMessage("Основание не относится к заказу продавца.")
	}
	work, err := store.ForFact(ctx, fact)
	if err != nil {
		return err
	}
	if work.Operation.ID != "" {
		return s.repeatFact(ctx, tx, work, digest)
	}
	now := s.clock.Now().UTC()
	o := moneyrefund.NewOperation(s.ids.NewUUID(), fact, digest, now)
	o.Source = source
	reserve(&work.Share, &o, now)
	return saveTransition(ctx, tx, work.Share, moneyrefund.Operation{}, o, now)
}

func (s *Service) repeatFact(ctx context.Context, tx ports.Tx, work ports.RefundWork, digest string) error {
	before := work.Operation
	if before.Digest == digest || before.Failure == moneyrefund.BasisConflict {
		return nil
	}
	work.Share.Blocked = true
	o := before
	o.Failure = moneyrefund.BasisConflict
	if o.State == moneyrefund.Pending {
		o.Defer(moneyrefund.Reconciling, moneyrefund.BasisConflict, nil)
	}
	return saveTransition(ctx, tx, work.Share, before, o, s.clock.Now().UTC())
}

func reserve(share *moneyrefund.Share, o *moneyrefund.Operation, now time.Time) {
	switch {
	case share.Blocked:
		o.Defer(moneyrefund.Reconciling, moneyrefund.BasisConflict, nil)
	case share.Payment == nil:
		o.Defer(moneyrefund.Reconciling, moneyrefund.PaymentUnavailable, nil)
	case share.Payment.Address != o.Fact.Address:
		share.Blocked = true
		o.Defer(moneyrefund.Reconciling, moneyrefund.BasisConflict, nil)
	case share.Confirmed:
		if err := share.Reserve(o); err != nil {
			share.Blocked = true
			o.Defer(moneyrefund.Reconciling, moneyrefund.BasisConflict, nil)
		}
	case !now.Before(o.CreatedAt.Add(paymentWait)):
		o.Defer(moneyrefund.Reconciling, moneyrefund.PaymentUnconfirmed, nil)
	default:
		next := o.CreatedAt.Add(paymentWait)
		o.Defer(moneyrefund.CheckingPayment, "", &next)
	}
}

func saveTransition(
	ctx context.Context, tx ports.Tx, share moneyrefund.Share, before, o moneyrefund.Operation, now time.Time,
) error {
	o.Advance(now)
	share.Version++
	if err := share.UpdateSummary(before, o); err != nil {
		return err
	}
	store := tx.MoneyRefunds()
	if err := store.SaveShare(ctx, o.Fact.Address, share); err != nil {
		return err
	}
	if err := store.SaveOperation(ctx, o); err != nil {
		return err
	}
	tasks := []ports.NewTask{taskFor(o, TaskProjection, now, now)}
	switch {
	case o.Stage == moneyrefund.Queued:
		tasks = append(tasks, taskFor(o, TaskExecute, now, now))
	case o.NextCheckAt != nil:
		tasks = append(tasks, taskFor(o, TaskExecute, now, *o.NextCheckAt))
	}
	return tx.Outbox().EnqueueBatch(ctx, tasks)
}

func taskFor(o moneyrefund.Operation, kind string, now, due time.Time) ports.NewTask {
	return ports.NewTask{
		Kind:        kind,
		TenantID:    o.Fact.TenantID,
		DedupKey:    kind + ":" + string(o.ID),
		Payload:     []byte(strconv.Quote(string(o.ID))),
		At:          now,
		AvailableAt: due,
	}
}

func fingerprint(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
