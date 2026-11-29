package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"time"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/config"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func catalogItemsCommand(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	args := os.Args[2:]
	if len(args) == 0 || (args[0] != "backfill" && args[0] != "backfill-images") {
		return errors.New("ожидается catalog-items backfill или backfill-images")
	}
	options := flag.NewFlagSet(args[0], flag.ContinueOnError)
	limit := options.Int("batch-size", 200, "число товаров в транзакции")
	var cursor string
	if args[0] == "backfill-images" {
		options.StringVar(&cursor, "after", "", "продолжить после ключа магазин~товар из журнала")
	}
	if err := options.Parse(args[1:]); err != nil {
		return err
	}
	if options.NArg() != 0 || *limit < 1 || *limit > 500 {
		return errors.New("размер пачки от 1 до 500")
	}
	pool, err := openCommandPool(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()
	if args[0] == "backfill-images" {
		var after ids.OfferID
		if cursor != "" {
			after, err = ids.ParseOfferID(cursor)
			if err != nil {
				return err
			}
		}
		store := postgres.NewItemImages(pool)
		for {
			next, updated, err := appcatalog.BackfillItemImagePage(ctx, store, cfg.Images, after, *limit)
			if err != nil || next == (ids.OfferID{}) {
				return err
			}
			logger.Info("галереи товаров площадки", "обновлено", updated, "after", next.String())
			after = next
		}
	}
	n, err := appcatalog.BackfillItems(ctx, postgres.NewUnitOfWork(pool), *limit, cfg.Images)
	logger.Info("присвоение номеров", "товаров", n)
	return err
}

func (s *server) publishItems(ctx context.Context) error {
	for ctx.Err() == nil {
		m, moveErr := s.app.itemOperator.MoveOffers(ctx)
		if moveErr != nil && ctx.Err() == nil {
			s.logger.Warn("перенос товаров", "error", moveErr)
		}
		n, err := s.app.itemProjection.Publish(ctx)
		if err != nil && ctx.Err() == nil {
			s.logger.Warn("индексация товаров площадки", "error", err)
		}
		if err == nil && (n > 0 || m > 0) {
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	return nil
}
