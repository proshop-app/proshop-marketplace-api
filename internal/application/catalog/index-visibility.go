package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Виды задач видимости регистрируются в разных полосах outbox.
const (
	TaskShopVisibility      = ports.TaskShopVisibility
	TaskShopVisibilitySweep = ports.TaskShopVisibilitySweep
)

type shopVisibilityPage struct {
	After    string `json:"after,omitempty"`
	Revision int64  `json:"revision,omitempty"`
}

// ScheduleShopVisibility меняет справочник и планирует публикацию новой видимости.
func ScheduleShopVisibility(
	ctx context.Context,
	tx ports.Tx,
	tenant ids.TenantID,
	source ports.ShopVisibilitySource,
	available bool,
	now time.Time,
) (bool, error) {
	changed, err := tx.StoreCards().SetOfferVisibility(ctx, tenant, source, available)
	if err != nil || !changed {
		return changed, err
	}
	if available {
		return true, tx.Outbox().Enqueue(ctx, shopVisibilityTask(tenant, shopVisibilityPage{}, now))
	}
	return true, tx.Outbox().Enqueue(ctx, ports.NewTask{
		Kind:     TaskShopVisibility,
		TenantID: tenant,
		DedupKey: TaskShopVisibility + ":" + string(tenant),
		Payload:  []byte("{}"),
		At:       now,
	})
}

func shopVisibilityTask(tenant ids.TenantID, page shopVisibilityPage, at time.Time) ports.NewTask {
	payload, _ := json.Marshal(page)
	key := TaskShopVisibilitySweep + ":" + string(tenant)
	if page.Revision != 0 {
		// Продолжение не вытесняет новый полный обход после смены ревизии.
		key = fmt.Sprintf("%s:%d:%s", key, page.Revision, page.After)
	}
	return ports.NewTask{
		Kind:     TaskShopVisibilitySweep,
		TenantID: tenant,
		DedupKey: key,
		Payload:  payload,
		At:       at,
	}
}

// PublishShopVisibility сообщает о скрытии до постановки фоновой уборки.
func (i *Indexer) PublishShopVisibility(ctx context.Context, task ports.Task) error {
	if task.Kind != TaskShopVisibility {
		return ErrInvalidTask
	}
	change, err := i.shopVisibility(ctx, task.TenantID)
	if err != nil || change.Revision == 0 || !change.Hidden {
		return err
	}
	if err := i.index.SetShopVisibility(ctx, change); err != nil {
		return err
	}
	return i.enqueueShopVisibility(ctx, task.TenantID, shopVisibilityPage{Revision: change.Revision})
}

func (i *Indexer) shopVisibility(ctx context.Context, tenant ids.TenantID) (ports.ShopOfferVisibility, error) {
	var change ports.ShopOfferVisibility
	err := i.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		var err error
		change, err = tx.StoreCards().OfferVisibility(ctx, tenant)
		return err
	})
	return change, err
}

// SweepShopVisibility подтверждает страницу и сохраняет продолжение в outbox.
func (i *Indexer) SweepShopVisibility(ctx context.Context, task ports.Task) error {
	var page shopVisibilityPage
	if task.Kind != TaskShopVisibilitySweep {
		return ErrInvalidTask
	}
	if err := json.Unmarshal(task.Payload, &page); err != nil {
		return ErrInvalidTask.Wrap(err)
	}
	change, states, err := i.loadShopVisibilityPage(ctx, task.TenantID, page)
	if err != nil || change.Revision == 0 {
		return err
	}
	hasMore := len(states) > i.batch
	if hasMore {
		states = states[:i.batch]
	}
	_, skipped, err := i.writeIndexPage(ctx, states, func(docs []ports.OfferDocument) error {
		return i.put(ctx, docs)
	})
	if err != nil {
		return err
	}
	i.observeIndexSkips(ctx, "tenant", "", skipped)
	if hasMore {
		return i.enqueueShopVisibility(ctx, task.TenantID, shopVisibilityPage{
			After:    states[len(states)-1].Key.Key,
			Revision: change.Revision,
		})
	}
	if change.Hidden {
		return nil
	}
	current, err := i.shopVisibility(ctx, task.TenantID)
	if err != nil || current.Revision != change.Revision {
		return err
	}
	return i.index.SetShopVisibility(ctx, change)
}

func (i *Indexer) loadShopVisibilityPage(
	ctx context.Context,
	tenant ids.TenantID,
	page shopVisibilityPage,
) (ports.ShopOfferVisibility, []ports.TileState, error) {
	var change ports.ShopOfferVisibility
	var states []ports.TileState
	err := i.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		var err error
		change, err = tx.StoreCards().OfferVisibility(ctx, tenant)
		if err != nil || change.Revision == 0 {
			return err
		}
		if page.Revision == 0 && change.Hidden || page.Revision != 0 && page.Revision != change.Revision {
			change = ports.ShopOfferVisibility{}
			return nil
		}
		states, err = tx.Offers().TilePage(ctx, ports.TilePage{
			TenantID: tenant,
			After:    ports.TileKey{Key: page.After},
			Limit:    i.batch + 1,
		})
		if err != nil {
			return err
		}
		// Плитки могли быть прочитаны уже после переключения магазина.
		current, err := tx.StoreCards().OfferVisibility(ctx, tenant)
		if current.Revision != change.Revision {
			change = ports.ShopOfferVisibility{}
		}
		return err
	})
	return change, states, err
}

func (i *Indexer) enqueueShopVisibility(ctx context.Context, tenant ids.TenantID, page shopVisibilityPage) error {
	return i.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return tx.Outbox().Enqueue(ctx, shopVisibilityTask(tenant, page, i.clock.Now()))
	})
}

func (i *Indexer) replayShopVisibility(
	ctx context.Context,
	put func([]ports.OfferDocument) error,
	result *RebuildResult,
) error {
	var after ids.TenantID
	for {
		var changes []ports.ShopOfferVisibility
		err := i.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
			var err error
			changes, err = tx.StoreCards().ChangedOfferVisibility(ctx, after, i.batch)
			return err
		})
		if err != nil {
			return err
		}
		for _, change := range changes {
			if err := i.replayTenant(ctx, change.TenantID, put, result); err != nil {
				return err
			}
		}
		if len(changes) < i.batch {
			return nil
		}
		after = changes[len(changes)-1].TenantID
	}
}
