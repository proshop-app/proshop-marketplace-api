package catalog

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (i *Indexer) catchUp(
	ctx context.Context,
	progress ports.IndexRebuildProgress,
	put func([]ports.OfferDocument) error,
	result *RebuildResult,
) error {
	// Пока проигрывается основной журнал, новый поток пишет в последний хвост.
	// Оба прохода конечны, а новая запись ключа переживёт подтверждение старой позиции.
	if err := i.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return tx.OfferIndexWork().RotateJournal(ctx, progress.Generation)
	}); err != nil {
		return err
	}
	if err := i.replayJournal(ctx, result, put, ports.JournalMain); err != nil {
		return err
	}
	if err := i.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return tx.OfferIndexWork().SealRebuild(ctx, progress.Generation)
	}); err != nil {
		return err
	}
	// После закрытия обычный outbox пишет в оба поколения либо уже в новое.
	return i.replayJournal(ctx, result, put, ports.JournalTail)
}

func (i *Indexer) replayJournal(
	ctx context.Context,
	result *RebuildResult,
	put func([]ports.OfferDocument) error,
	epoch ports.JournalEpoch,
) error {
	for {
		var keys []ports.OfferKey
		var states []ports.TileState
		err := i.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
			var err error
			keys, err = tx.OfferIndexWork().Journal(ctx, result.Generation, epoch, i.batch)
			if err != nil || len(keys) == 0 {
				return err
			}
			var tiles []ports.TileKey
			var offers []ids.OfferID
			for _, key := range keys {
				if tile, former := formerTileKey(key.ProductID); former {
					tiles = append(tiles, ports.TileKey{TenantID: key.TenantID, Key: tile})
				} else if key.ProductID != "" {
					offers = append(offers, ids.OfferID{Tenant: key.TenantID, Product: key.ProductID})
				}
			}
			if len(offers) == 0 && len(tiles) == 0 {
				return nil
			}
			states, err = tx.Offers().Tiles(ctx, offers, tiles)
			return err
		})
		if err != nil || len(keys) == 0 {
			return err
		}
		if err := i.replayJournalPage(ctx, keys, states, put, result, epoch); err != nil {
			return err
		}
		if len(keys) < i.batch {
			return nil
		}
	}
}

func (i *Indexer) replayJournalPage(
	ctx context.Context,
	keys []ports.OfferKey,
	states []ports.TileState,
	put func([]ports.OfferDocument) error,
	result *RebuildResult,
	epoch ports.JournalEpoch,
) error {
	for _, key := range keys {
		if key.ProductID == "" {
			if err := i.replayTenant(ctx, key.TenantID, put, result); err != nil {
				return err
			}
		}
	}
	if err := i.writeJournalPage(ctx, states, put, result); err != nil {
		return err
	}
	return i.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return tx.OfferIndexWork().AcknowledgeJournal(ctx, result.Generation, epoch, keys)
	})
}

func (i *Indexer) replayTenant(
	ctx context.Context,
	tenant ids.TenantID,
	put func([]ports.OfferDocument) error,
	result *RebuildResult,
) error {
	var after ports.TileKey
	for {
		var states []ports.TileState
		err := i.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
			var err error
			states, err = tx.Offers().TilePage(ctx, ports.TilePage{
				TenantID: tenant,
				After:    after,
				Limit:    i.batch,
			})
			return err
		})
		if err != nil {
			return err
		}
		if err := i.writeJournalPage(ctx, states, put, result); err != nil || len(states) < i.batch {
			return err
		}
		after = states[len(states)-1].Key
	}
}

func (i *Indexer) writeJournalPage(
	ctx context.Context,
	states []ports.TileState,
	put func([]ports.OfferDocument) error,
	result *RebuildResult,
) error {
	if len(states) == 0 {
		return nil
	}
	count, skipped, err := i.writeIndexPage(ctx, states, put)
	if err != nil {
		return err
	}
	result.CaughtUp += count
	result.Skipped += len(skipped)
	i.observeIndexSkips(ctx, "catch_up", result.Generation, skipped)
	return nil
}
