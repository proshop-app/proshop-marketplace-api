package catalog

import (
	"context"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
)

// BackfillItems заполняет незанятые ссылки с фиксацией каждой пачки.
func BackfillItems(
	ctx context.Context, uow ports.UnitOfWork, limit int, storage catalog.ImageStorageOrigin,
) (int, error) {
	total := 0
	for {
		var count int
		err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
			store := tx.CatalogItemLinks()
			products, err := store.ClaimUnassigned(ctx, limit)
			if err != nil {
				return err
			}
			count = len(products)
			inputs := make([]catalog.ItemInput, 0, count)
			tasks := make([]ports.NewTask, 0, count)
			now := time.Now()
			for _, state := range products {
				inputs = append(inputs, itemInput(state, 0, storage))
				tasks = append(tasks, ports.SyncOfferTask(state.TenantID, state.ProductID, now))
			}
			if err := assignItems(ctx, store, inputs); err != nil {
				return err
			}
			if count == 0 {
				return nil
			}
			return tx.Outbox().EnqueueBatch(ctx, tasks)
		})
		if err != nil || count == 0 {
			return total, err
		}
		total += count
	}
}
