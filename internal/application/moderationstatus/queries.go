package moderationstatus

import (
	"context"
	"errors"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// MaxProductIDs ограничивает одну пачку статусов магазина.
const MaxProductIDs = 200

// Snapshot содержит текущую обратную связь; неизвестные и удалённые товары пропускаются.
type Snapshot struct {
	Items       []OfferStatusView `json:"items"`
	Participant *ParticipantEvent `json:"participant"`
}

// OfferStatusView добавляет фактическую связь к ответу чтения статуса.
type OfferStatusView struct {
	*OfferEvent
	ItemID         *string `json:"itemId"`
	ItemLinkSource *string `json:"itemLinkSource"`
	ItemLinkState  string  `json:"itemLinkState"`
}

// Get использует тот же расчёт, что и outbox, без публикации событий и записи состояния.
func (s *Service) Get(ctx context.Context, tenant ids.TenantID, products []ids.ProductID) (Snapshot, error) {
	result := Snapshot{Items: []OfferStatusView{}}
	if len(products) > MaxProductIDs {
		return result, moderation.ErrInvalid
	}
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		at := s.clock.Now().UTC().Format(time.RFC3339)
		var err error
		if len(products) > 0 {
			result.Items, err = offerStatusViews(ctx, tx, tenant, products, at)
			return err
		}
		result.Participant, err = participantEvent(ctx, tx, tenant, at)
		if errors.Is(err, participant.ErrNotFound) {
			return nil
		}
		return err
	})
	return result, err
}

func offerStatusViews(
	ctx context.Context, tx ports.Tx, tenant ids.TenantID, products []ids.ProductID, at string,
) ([]OfferStatusView, error) {
	keys := make([]ids.OfferID, 0, len(products))
	for _, product := range products {
		keys = append(keys, ids.OfferID{Tenant: tenant, Product: product})
	}
	statuses, err := tx.Offers().StatusBatch(ctx, keys)
	if err != nil {
		return nil, err
	}
	views := make([]OfferStatusView, 0, len(statuses))
	for _, status := range statuses {
		if status.Deleted {
			continue
		}
		if status.Err != nil {
			return nil, status.Err
		}
		state := status.ItemLinkState
		if state == "" {
			state = "none"
		}
		views = append(views, OfferStatusView{
			OfferEvent:     statusEvent(status, at),
			ItemID:         status.ItemID,
			ItemLinkSource: status.ItemLinkSource,
			ItemLinkState:  state,
		})
	}
	return views, nil
}
