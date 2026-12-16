package promotion

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
)

// transition — переход заявки, который осталось записать.
type transition struct {
	campaign *promotion.Campaign
	before   promotion.Status
	decision promotion.Decision
}

// journal сохраняет заявку вместе с записью решения и задачей на расчёт.
type journal struct {
	metrics ports.PromotionMetrics
}

func (j journal) save(ctx context.Context, tx ports.Tx, t transition) error {
	if err := tx.Promotion().Save(ctx, t.campaign); err != nil {
		return err
	}
	state := t.campaign.State()
	if err := tx.Promotion().AddDecision(ctx, state.ID, t.decision); err != nil {
		return err
	}
	if state.Payment.Unsettled() {
		task := ports.PromotionPaymentTask(state.TenantID, state.ID, t.decision.At)
		if err := tx.Outbox().Enqueue(ctx, task); err != nil {
			return err
		}
	}
	if j.metrics != nil {
		tx.AfterCommit(func() { j.metrics.PromotionTransition(state, t.before) })
	}
	return nil
}
