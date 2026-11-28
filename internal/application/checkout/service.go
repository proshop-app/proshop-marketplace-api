// Package checkout — покупка, расчёты доставки и независимые заказы магазинов.
package checkout

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Config — сроки расчётов.
type Config struct {
	SearchBuyerKeys ports.SearchBuyerKey
	// OrderCallTimeout — уже настроенный HTTP-бюджет адаптера; аренда не должна пережидать его.
	OrderCallTimeout time.Duration
	// QuoteTTL — дольше этого цена доставки не держится, что бы ни обещал магазин.
	QuoteTTL time.Duration
	// PaymentStub включает единственную доступную сейчас оплату без движения денег.
	PaymentStub bool
	// ReturnBaseURL — MARKETPLACE_PUBLIC_URL витрины.
	ReturnBaseURL string
	CartTTL       time.Duration
	// QuoteTimeout — сколько ждать ответа магазина на расчёт.
	QuoteTimeout time.Duration
}

// Service — покупка покупателя.
type Service struct {
	actions  ports.RateLimiter
	observer ports.CheckoutObserver
	carts    ports.CartVerifier
	uow      ports.UnitOfWork
	platform ports.PlatformAPI
	points   ports.PickupLookup
	ids      ports.IDs
	clock    ports.Clock
	config   Config
}

// NewService — сценарии покупки.
func NewService(
	uow ports.UnitOfWork,
	platform ports.PlatformAPI,
	points ports.PickupLookup,
	carts ports.CartVerifier,
	identities ports.IDs,
	clock ports.Clock,
	config Config,
) *Service {
	return &Service{
		carts:    carts,
		uow:      uow,
		platform: platform,
		points:   points,
		ids:      identities,
		clock:    clock,
		config:   config,
	}
}

// Get — покупка покупателя.
func (s *Service) Get(ctx context.Context, buyerID, checkoutID ids.UUID) (checkout.State, error) {
	c, err := s.LoadForBuyer(ctx, buyerID, checkoutID)
	if err != nil {
		return checkout.State{}, err
	}

	return s.paymentView(ctx, c)
}

// LoadForBuyer читает сохранённую покупку владельца и применяет общую политику ошибок чтения.
func (s *Service) LoadForBuyer(
	ctx context.Context,
	buyerID, checkoutID ids.UUID,
) (*checkout.Checkout, error) {
	var found *checkout.Checkout
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		var err error
		found, err = tx.Checkouts().GetForBuyer(ctx, buyerID, checkoutID)

		return err
	})
	if err != nil {
		return nil, buyerReadError(ctx, buyerID, err, s.observer)
	}
	return found, nil
}

func (s *Service) byKey(ctx context.Context, buyerID ids.UUID, key string) (checkout.State, error) {
	var state checkout.State
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		found, err := tx.Checkouts().ByKey(ctx, buyerID, key)
		if err != nil {
			return err
		}

		state = found.State()

		return nil
	})

	return state, buyerReadError(ctx, buyerID, err, s.observer)
}

func (s *Service) update(
	ctx context.Context,
	buyerID, checkoutID ids.UUID,
	mutate func(*checkout.Checkout, time.Time) error,
) (checkout.State, error) {
	var state checkout.State
	var err error
	for range 3 {
		state, err = s.updateSelection(ctx, buyerID, checkoutID, nil, mutate)
		if !errors.Is(err, checkout.ErrConflict) {
			break
		}
	}
	return state, err
}

func (s *Service) verifyOnPromoError(ctx context.Context, buyerID ids.UUID, cause error) error {
	if errors.Is(cause, checkout.ErrPromoInvalid) {
		s.verifyCart(ctx, buyerID)
	}
	return cause
}

// Перепроверка корзины вторична: её сбой не отменяет результат операции покупки.
func (s *Service) verifyCart(ctx context.Context, buyerID ids.UUID) {
	if _, err := s.carts.Verify(ctx, buyerID); err != nil {
		slog.Warn("не удалось перепроверить корзину", "buyerId", string(buyerID), "error", err)
	}
}

// SetObserver подключает журнал и метрики при сборке сервиса.
func (s *Service) SetObserver(observer ports.CheckoutObserver) { s.observer = observer }

func (s *Service) observeTransitions(tx ports.Tx, before, after checkout.State) {
	if s.observer == nil {
		return
	}
	for i, g := range after.Groups {
		old := before.Groups[i]
		events := make([]string, 0, 6)
		if g.CancellationConfirmed && !old.CancellationConfirmed {
			events = append(events, "cancellation_confirmed")
		}
		if g.CancellationBlocked && !old.CancellationBlocked {
			events = append(events, "cancellation_refused")
		}
		if g.Status == checkout.GroupUnconfirmed && old.Status != g.Status {
			events = append(events, "creation_expired")
		}
		if g.ReconciliationRequired && !old.ReconciliationRequired {
			events = append(events, "reconciliation_required")
		}
		if g.Abandoned && g.OrderID != "" && old.OrderID == "" {
			events = append(events, "late_order")
		}
		if g.Reason == "buyer_cancelled" && old.Reason != g.Reason {
			events = append(events, "buyer_cancelled")
		}
		for _, event := range events {
			tx.AfterCommit(func() { s.observer.RecordCheckoutEvent(g.TenantID, after.ID, event) })
		}
	}
}
