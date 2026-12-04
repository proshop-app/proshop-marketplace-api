package catalog

import (
	"context"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/offerview"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// ItemRebuilder добавляет документы товаров в новое поколение.
type ItemRebuilder interface {
	RebuildItems(context.Context, string) error
}

// Indexer переносит предложения и товары площадки в поисковое поколение.
type Indexer struct {
	images            catalog.ImageStorageOrigin
	items             ItemRebuilder
	maintenanceSignal func()
	batchObserver     ports.OfferBatchObserver
	skipObserver      ports.OfferIndexSkipObserver
	variants          *VariantKeys
	uow               ports.UnitOfWork
	index             ports.OfferIndex
	clock             ports.Clock
	batch             int
	refreshDelay      time.Duration
	lock              ports.IndexRebuildLock
}

// NewIndexer — синхронизация индекса пачками по batch предложений.
func NewIndexer(
	items ItemRebuilder,
	uow ports.UnitOfWork,
	index ports.OfferIndex,
	clock ports.Clock,
	batch int,
	lock ports.IndexRebuildLock,
	variants *VariantKeys,
	refreshDelay time.Duration,
) *Indexer {
	return &Indexer{
		items:        items,
		uow:          uow,
		index:        index,
		clock:        clock,
		batch:        batch,
		lock:         lock,
		variants:     variants,
		refreshDelay: refreshDelay,
	}
}

// HandleTask — обработчик задач синхронизации из outbox.
func (i *Indexer) HandleTask(ctx context.Context, task ports.Task) error {
	tenantID, productID, err := decodeTask(task)
	if err != nil {
		return err
	}

	switch task.Kind {
	case ports.TaskSyncOffer:

		return i.SyncOffer(ctx, tenantID, productID)

	case ports.TaskSyncTenant:

		return i.syncTenantTaskPage(ctx, tenantID)
	default:

		return ErrInvalidTask.WithMessage("неизвестная задача: " + task.Kind)
	}
}

// SyncOffer переписывает одно предложение. Товар магазина, который не
// участвует в маркетплейсе, в индекс не попадает.
func (i *Indexer) SyncOffer(ctx context.Context, tenantID ids.TenantID, productID ids.ProductID) error {
	task := ports.SyncOfferTask(tenantID, productID, i.clock.Now())
	if key, former := formerTileKey(productID); former {
		task = syncFormerTileTask(tenantID, key, i.clock.Now())
	}
	return i.HandleOfferBatch(ctx, []ports.Task{{
		Kind:     task.Kind,
		TenantID: task.TenantID,
		Payload:  task.Payload,
	}})[0]
}

func (i *Indexer) scheduleStoreSummaryChanges(ctx context.Context, tx ports.Tx, states []ports.OfferState) error {
	var keys []ids.OfferID
	for _, state := range states {
		if state.Participant != nil && state.StoreSummaryPending {
			p := state.Product.State()
			keys = append(keys, ids.OfferID{Tenant: p.TenantID, Product: p.ProductID})
		}
	}
	if len(keys) == 0 {
		return nil
	}
	return tx.StoreCards().ScheduleChanges(ctx, keys, i.clock.Now().Add(i.refreshDelay))
}

// SyncTenant обновляет все предложения магазина после изменения данных продавца
// или восстановления участия.
func (i *Indexer) SyncTenant(ctx context.Context, tenantID ids.TenantID) error {
	var after ids.ProductID
	put := func(docs []ports.OfferDocument) error {
		return i.put(ctx, docs)
	}

	for {
		var states []ports.TileState

		err := i.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
			var err error
			states, err = tx.Offers().TilePage(ctx, ports.TilePage{
				TenantID: tenantID,
				After:    ports.TileKey{Key: string(after)},
				Limit:    i.batch,
			})
			if err != nil || after != "" {
				return err
			}
			return tx.Outbox().Enqueue(ctx, ports.StoreCardTask(tenantID, i.clock.Now().Add(i.refreshDelay)))
		})

		if err != nil {
			return err
		}

		if len(states) == 0 {
			return nil
		}

		_, skipped, err := i.writeIndexPage(ctx, states, put)
		if err != nil {
			return err
		}
		i.observeIndexSkips(ctx, "tenant", "", skipped)

		after = ids.ProductID(states[len(states)-1].Key.Key)

		if len(states) < i.batch {
			return nil
		}
	}
}

// Document сохраняет вход для витрины продвижения и двойника чтения карточек.
func Document(state ports.OfferState) (ports.OfferDocument, bool) {
	return offerview.Document(state)
}

// SetMaintenanceSignal подключает запуск обслуживания после обращений по записи.
func (i *Indexer) SetMaintenanceSignal(signal func()) {
	i.maintenanceSignal = signal
}

func (i *Indexer) put(ctx context.Context, docs []ports.OfferDocument) error {
	err := i.index.Put(ctx, docs)
	if i.maintenanceSignal != nil && len(docs) > 0 {
		i.maintenanceSignal()
	}
	return err
}

// Maintain собирает отсутствующий индекс (первый запуск или потеря кластера),
// возобновляет сборку или перераспределяет выросший каталог. Сборка идёт в фоне
// под общей advisory lock: её ведёт одна реплика, старт процесса и выдача
// остальным путям от поиска не зависят.
func (i *Indexer) Maintain(ctx context.Context) (bool, error) {
	needed, err := i.rebuildNeeded(ctx)
	if err != nil || !needed {
		return false, err
	}
	// Решение перечитывается под блокировкой: сосед мог уже завершить сборку.
	rebuilt := false
	err = i.lock.WithLock(ctx, func(ctx context.Context) error {
		needed, err := i.rebuildNeeded(ctx)
		if err != nil || !needed {
			return err
		}
		_, err = i.rebuild(ctx)
		rebuilt = err == nil
		return err
	})
	return rebuilt, err
}

// rebuildNeeded — рабочего поколения нет либо поиск просит перенос.
func (i *Indexer) rebuildNeeded(ctx context.Context) (bool, error) {
	exists, err := i.index.Exists(ctx)
	if err != nil || !exists {
		return err == nil, err
	}
	return i.index.NeedsRebuild(ctx)
}

// SetImageOrigin настраивает адреса оригиналов для копирования из плитки.
func (i *Indexer) SetImageOrigin(origin catalog.ImageStorageOrigin) {
	i.images = origin
}
