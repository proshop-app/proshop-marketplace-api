package promotion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
)

// paymentTitleLimit оставляет место подробностям в истории счёта.
const paymentTitleLimit = 120

// surfaceNames — места показа словами для истории счёта.
var surfaceNames = map[string]string{
	promotion.CategorySlot: "категория",
	promotion.SearchSlot:   "поиск",
}

// PaymentsConfig содержит счёт и бизнес-пояс размещений.
type PaymentsConfig struct {
	Account  ports.AdAccount
	Location *time.Location
	Metrics  ports.PromotionMetrics
}

// Payments ведёт деньги заявок на лицевом счёте магазина.
type Payments struct {
	uow      ports.UnitOfWork
	clock    ports.Clock
	account  ports.AdAccount
	location *time.Location
	journal  journal
}

// NewPayments связывает заявки со счётом консоли.
func NewPayments(uow ports.UnitOfWork, clock ports.Clock, config PaymentsConfig) *Payments {
	return &Payments{
		uow:      uow,
		clock:    clock,
		account:  config.Account,
		location: config.Location,
		journal:  journal{metrics: config.Metrics},
	}
}

// HandleTask доводит расчёт, который не завершился в запросе.
func (s *Payments) HandleTask(ctx context.Context, task ports.Task) error {
	var payload ports.PromotionPaymentPayload
	if err := json.Unmarshal(task.Payload, &payload); err != nil || payload.CampaignID == "" {
		return promotion.ErrInvalid
	}
	var state promotion.CampaignState
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		c, err := tx.Promotion().Get(ctx, payload.CampaignID)
		if err == nil {
			state = c.State()
		}
		return err
	})
	if errors.Is(err, promotion.ErrNotFound) {
		return nil
	}
	if err != nil || !state.Payment.Unsettled() {
		return err
	}
	_, err = s.settle(ctx, state)
	if _, declined := declinedPayment(err); declined {
		return nil
	}
	return err
}

// settle выполняет намерение заявки на счёте и записывает ответ. Вызов идёт вне транзакции:
// соединение с базой не ждёт чужой сервис, а повтор после сбоя денег второй раз не двигает.
func (s *Payments) settle(ctx context.Context, state promotion.CampaignState) (Campaign, error) {
	refusal := s.execute(ctx, state)
	_, declined := declinedPayment(refusal)
	if refusal != nil && !declined {
		return Campaign{}, refusal
	}
	var result Campaign
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		c, err := tx.Promotion().Get(ctx, state.ID)
		if err != nil {
			return err
		}
		// Пока счёт отвечал, заявку могли остановить: новое намерение выполнит повтор.
		if c.State().Payment != state.Payment {
			return promotion.ErrConflict
		}
		if err := s.record(ctx, tx, c, refusal); err != nil {
			return err
		}
		result, err = campaignView(ctx, tx, c.State())
		return err
	})
	if err != nil {
		return Campaign{}, err
	}
	return result, refusal
}

// record пишет ответ счёта: отказ возвращает заявку в черновик с записью в истории.
func (s *Payments) record(ctx context.Context, tx ports.Tx, c *promotion.Campaign, refusal error) error {
	now, before := s.clock.Now().In(s.location), c.State().Status
	reason, declined := declinedPayment(refusal)
	if !declined {
		c.SettlePayment(now)
		return tx.Promotion().Save(ctx, c)
	}
	c.DeclinePayment(reason, now)
	return s.journal.save(ctx, tx, transition{
		campaign: c,
		before:   before,
		decision: promotion.Decision{
			At:     now,
			Actor:  promotion.ActorSystem,
			Action: promotion.Decline,
			Note:   refusal.Error(),
		},
	})
}

func (s *Payments) execute(ctx context.Context, state promotion.CampaignState) error {
	account, payment := s.account, state.Payment
	switch payment.Status {
	case promotion.Reserving:
		hold, err := s.hold(state)
		if err != nil {
			return err
		}
		return account.Hold(ctx, hold)
	case promotion.Charging:
		return account.Capture(ctx, payment.Hold)
	case promotion.Releasing:
		return account.Release(ctx, payment.Hold)
	case promotion.Refunding:
		// Остановить могли раньше, чем прошло списание.
		if err := account.Capture(ctx, payment.Hold); err != nil {
			return err
		}
		return account.Refund(ctx, payment.Hold, payment.Refund)
	default:
		return nil
	}
}

func (s *Payments) hold(state promotion.CampaignState) (ports.AdHold, error) {
	weeks, err := state.Period.Weeks(s.location)
	if err != nil {
		return ports.AdHold{}, err
	}
	weekPrice, err := state.Price.MulRatio(1, int64(len(weeks)))
	if err != nil {
		return ports.AdHold{}, err
	}
	return ports.AdHold{
		Reference:   state.Payment.Hold,
		TenantID:    state.TenantID,
		Amount:      state.Price,
		Description: paymentDescription(state),
		EndsOn:      state.Period.To,
		WeekPrice:   weekPrice,
	}, nil
}

// paymentDescription попадает в историю счёта; название заявки магазин задаёт сам.
func paymentDescription(state promotion.CampaignState) string {
	title := []rune(state.Title)
	if len(title) > paymentTitleLimit {
		title = title[:paymentTitleLimit]
	}
	return fmt.Sprintf("Реклама «%s»: %s, позиция %d", string(title), surfaceNames[state.PlacementCode], state.Position)
}

// declinedPayment — окончательный отказ счёта: денег нет и повтор их не добавит.
func declinedPayment(err error) (promotion.PaymentStatus, bool) {
	switch {
	case errors.Is(err, promotion.ErrInsufficientFunds):
		return promotion.Insufficient, true
	case errors.Is(err, promotion.ErrAccountMissing):
		return promotion.Pending, true
	default:
		return "", false
	}
}

// settled отвечает за решение с деньгами сразу. Счёт недоступен — решение уже записано,
// расчёт доведёт задача, а заявка покажет, что он ещё идёт.
func (s *Payments) settled(ctx context.Context, campaign Campaign) (Campaign, error) {
	if !campaign.Payment.Unsettled() {
		return campaign, nil
	}
	result, err := s.settle(ctx, campaign.CampaignState)
	if _, declined := declinedPayment(err); declined {
		return Campaign{}, err
	}
	if err != nil {
		return campaign, nil //nolint:nilerr // расчёт повторит задача из той же транзакции
	}
	return result, nil
}
