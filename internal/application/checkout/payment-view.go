package checkout

import (
	"context"
	"errors"

	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// PaymentView содержит данные для открытия кассы покупки.
type PaymentView struct {
	ReturnURL string
	Amount    money.Money
	Paid      bool
}

// StartPayment готовит оплату и добавляет снимок к отказу, если он доступен.
func (s *Service) StartPayment(ctx context.Context, buyerID, id ids.UUID) (ViewResult, error) {
	state, err := s.Pay(ctx, buyerID, id)
	if err == nil {
		return ViewResult{}, nil
	}
	return s.PrepareCheckoutView(ctx, buyerID, state, err)
}

// PaymentView проверяет доступ и рассчитывает сумму для кассы.
func (s *Service) PaymentView(ctx context.Context, buyerID, id ids.UUID) (PaymentView, error) {
	state, err := s.Payment(ctx, buyerID, id)
	if err != nil {
		return PaymentView{}, err
	}
	amount, err := PaymentAmount(state)
	if err != nil {
		return PaymentView{}, err
	}
	return PaymentView{
		ReturnURL: s.PaymentReturnURL(id),
		Amount:    amount,
		Paid:      checkout.Restore(state).PaymentComplete(),
	}, nil
}

// FinishPayment подтверждает оплату или проверяет покупку при возврате из кассы.
func (s *Service) FinishPayment(
	ctx context.Context,
	buyerID, id ids.UUID,
	confirm bool,
) (string, ViewResult, error) {
	var err error
	if confirm {
		err = s.ConfirmPayment(ctx, buyerID, id)
	} else {
		_, err = s.Payment(ctx, buyerID, id)
	}
	if err == nil {
		return s.PaymentReturnURL(id), ViewResult{}, nil
	}
	var failure *PaymentFailure
	if errors.As(err, &failure) && failure.State.ID != "" {
		result, err := s.PrepareCheckoutView(ctx, buyerID, failure.State, err)
		return "", result, err
	}
	return "", ViewResult{}, err
}
