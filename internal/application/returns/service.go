// Package returns выполняет сценарии подачи заявок и разрешения споров.
package returns

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Service управляет подачей, локальной проекцией и командами по спорам.
type Service struct {
	moneyRefunds ports.RefundIntake
	uow          ports.UnitOfWork
	reader       ports.ReturnReader
	shops        ports.SellerReturns
	limiter      ports.RateLimiter
	clock        ports.Clock
}

// Event связывает снимок магазина с покупкой и отметкой доставки.
type Event struct {
	MoneyRefundBasisVersion int
	EventID                 string
	PurchaseID              ids.UUID
	Snapshot                returns.Snapshot
}

// NewService связывает сценарии с портами проекции, магазина и авторизации частоты.
func NewService(
	uow ports.UnitOfWork, reader ports.ReturnReader,
	shops ports.SellerReturns, limiter ports.RateLimiter, clock ports.Clock,
) *Service {
	return &Service{
		uow:     uow,
		reader:  reader,
		shops:   shops,
		limiter: limiter,
		clock:   clock,
	}
}

// WithMoneyRefunds подключает денежный переход к транзакции приёмки.
func (s *Service) WithMoneyRefunds(refunds ports.RefundIntake) *Service {
	s.moneyRefunds = refunds
	return s
}

// ApplyEvent фиксирует отметку доставки и ревизию в одной транзакции.
func (s *Service) ApplyEvent(ctx context.Context, event Event) error {
	fact, err := receiptFact(event)
	if err != nil {
		return err
	}
	return s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		if fact.Kind != "" {
			digest, err := s.moneyRefunds.MarkFact(ctx, tx, event.EventID, fact)
			if err != nil || digest == "" {
				return err
			}
			if err := tx.Returns().Apply(ctx, event.PurchaseID, event.Snapshot); err != nil {
				return err
			}
			source := moneyrefund.Source{EventID: event.EventID, Revision: event.Snapshot.Revision}
			return s.moneyRefunds.Admit(ctx, tx, fact, source, digest)
		}
		fresh, err := tx.Inbox().MarkProcessed(ctx, event.EventID, s.clock.Now())
		if err != nil || !fresh {
			return err
		}
		return tx.Returns().Apply(ctx, event.PurchaseID, event.Snapshot)
	})
}

func (s *Service) allowAction(ctx context.Context, buyer ids.UUID) error {
	if s.limiter == nil {
		return nil
	}
	allowed, _, err := s.limiter.Allow(ctx, "return-action:"+string(buyer), actionLimit, actionWindow)
	if err != nil {
		return err
	}
	if !allowed {
		return returns.ErrLimited
	}
	return nil
}
