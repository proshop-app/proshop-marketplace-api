package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/proshop-app/proshop-marketplace/internal/config"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/telemetry"
)

// command — команда процесса.
type command func(ctx context.Context, cfg config.Config, logger *slog.Logger) error

// commands — команды по имени; без имени — serve.
var commands = map[string]command{
	projectionRecoveryCommand: recoverProjectionReview,
	"moderation":              moderationReevaluate,
	"serve":                   serve,
	"reindex":                 reindex,
	"reference":               referenceDelivery,
	"catalog-items":           catalogItemsCommand,
}

// run проверяет окружение и выполняет команду до сигнала остановки; результат — код выхода.
func run() int {
	name := "serve"
	if len(os.Args) > 1 {
		name = os.Args[1]
	}
	cfg, err := commandConfig(name, os.LookupEnv)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}

	cmd, ok := commands[name]
	if !ok {
		fmt.Fprintf(os.Stderr, "неизвестная команда %q: serve, reindex или reference\n", name)

		return 2
	}

	logger := telemetry.NewLogger(cfg.LogLevel, os.Stdout)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := cmd(ctx, cfg, logger); err != nil {
		logger.Error("процесс завершился с ошибкой", slog.Any("error", err))

		return 1
	}

	return 0
}

// Maintenance-команды читают только нужные настройки и не требуют секретов HTTP и Kafka.
func commandConfig(name string, env func(string) (string, bool)) (config.Config, error) {
	if name == projectionRecoveryCommand {
		database, err := config.LoadDatabase(env)
		if err != nil {
			return config.Config{}, err
		}
		moderation, err := config.LoadModeration(env)

		return config.Config{Database: database, Moderation: moderation, LogLevel: "info"}, err
	}
	if name == "catalog-items" {
		return config.LoadCatalogItems(env)
	}
	if name == "reference" {
		database, err := config.LoadDatabase(env)
		return config.Config{Database: database, LogLevel: "info"}, err
	}
	return config.Load(env)
}
