package fake

import (
	"context"
	"encoding/json"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake/transaction"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type outbox struct{ d *data }

func (o outbox) Enqueue(_ context.Context, task ports.NewTask) error {
	o.recordIndexTask(task)
	next := task.AvailableAt
	if next.IsZero() {
		next = task.At
	}
	if task.DedupKey != "" {
		for i, row := range o.d.outbox {
			if row.DedupKey == task.DedupKey && row.DoneAt == nil && row.Attempts == 0 {
				if next.Before(row.NextAt) {
					o.d.outbox[i].NextAt = next
				}
				return nil
			}
		}
	}

	o.d.nextTaskID++
	o.d.outbox = append(o.d.outbox, transaction.OutboxRow{
		ID:        o.d.nextTaskID,
		Kind:      task.Kind,
		TenantID:  task.TenantID,
		DedupKey:  task.DedupKey,
		Payload:   task.Payload,
		NextAt:    next,
		CreatedAt: task.At,
	})

	return nil
}

func (o outbox) recordIndexTask(task ports.NewTask) {
	if o.d.indexCapture == ports.JournalSealed {
		return
	}

	key := ports.OfferKey{TenantID: task.TenantID}
	switch task.Kind {
	case ports.TaskSyncOffer:
		var payload struct {
			ProductID ids.ProductID `json:"productId"`
			TileKey   string        `json:"tileKey"`
		}
		if json.Unmarshal(task.Payload, &payload) != nil {
			return
		}
		key.ProductID = payload.ProductID
		if key.ProductID == "" {
			if payload.TileKey == "" {
				return
			}
			key.ProductID = ids.ProductID(ports.TileDocumentPrefix + payload.TileKey)
		}
	case ports.TaskSyncTenant, ports.TaskShopVisibility, ports.TaskShopVisibilitySweep:
	default:
		return
	}
	o.d.indexJournal[key] = o.d.indexCapture
}

func (o outbox) EnqueueBatch(ctx context.Context, tasks []ports.NewTask) error {
	for _, task := range tasks {
		if err := o.Enqueue(ctx, task); err != nil {
			return err
		}
	}
	return nil
}
