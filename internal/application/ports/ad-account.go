package ports

import (
	"context"
	"encoding/json"
	"time"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

const (
	// TaskPromotionPayment доводит деньги заявки до состояния, которого требует её решение.
	TaskPromotionPayment = "promotion.payment"

	// promotionPaymentDelay даёт запросу самому получить ответ счёта; задача нужна, если он не успел.
	promotionPaymentDelay = 30 * time.Second
)

// AdHold — заморозка на лицевом счёте под заявку на рекламу.
type AdHold struct {
	Reference   ids.UUID
	TenantID    ids.TenantID
	Amount      money.Money
	Description string
	// EndsOn и WeekPrice нужны счёту для письма о том, что на новую неделю не хватает денег.
	EndsOn    string
	WeekPrice money.Money
}

// AdAccount — лицевой счёт владельца магазина в консоли. Каждая команда повторяема.
type AdAccount interface {
	// Hold отвечает promotion.FundsError, когда денег не хватает, и promotion.ErrAccountMissing,
	// когда счёта у магазина нет.
	Hold(ctx context.Context, hold AdHold) error
	Capture(ctx context.Context, reference ids.UUID) error
	Release(ctx context.Context, reference ids.UUID) error
	// Refund называет итоговую сумму возврата, а не прибавку.
	Refund(ctx context.Context, reference ids.UUID, total money.Money) error
}

// PromotionPaymentPayload указывает заявку; остальное обработчик читает из неё самой.
type PromotionPaymentPayload struct {
	CampaignID ids.UUID `json:"campaignId"`
}

// PromotionPaymentTask — страховка на случай, если счёт не ответил сразу.
func PromotionPaymentTask(tenant ids.TenantID, campaign ids.UUID, at time.Time) NewTask {
	payload, _ := json.Marshal(PromotionPaymentPayload{CampaignID: campaign})

	return NewTask{
		Kind:        TaskPromotionPayment,
		TenantID:    tenant,
		DedupKey:    TaskPromotionPayment + ":" + string(campaign),
		Payload:     payload,
		At:          at,
		AvailableAt: at.Add(promotionPaymentDelay),
	}
}
