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
)

func catalogItemsCommand(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	args := os.Args[2:]
	if len(args) == 0 || args[0] != "backfill" {
		return errors.New("ожидается catalog-items backfill")
	}
	options := flag.NewFlagSet("backfill", flag.ContinueOnError)
	limit := options.Int("batch-size", 200, "число товаров в транзакции")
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
	n, err := appcatalog.BackfillItems(ctx, postgres.NewUnitOfWork(pool), *limit)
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
