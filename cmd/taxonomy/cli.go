// Команда taxonomy проверяет и загружает готовый каталог без запуска API и брокеров.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	appmoderation "github.com/proshop-app/proshop-marketplace/internal/application/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/random"

	app "github.com/proshop-app/proshop-marketplace/internal/application/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/config"
	domaintaxonomy "github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/clock"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/redis"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/taxonomydata"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

const commandTimeout = 2 * time.Minute

type bundleExport struct {
	Release    int64                     `json:"release"`
	Checksum   string                    `json:"checksum"`
	Definition domaintaxonomy.Definition `json:"definition"`
}

type bundleInfo struct {
	ReplaceCategories bool                  `json:"replaceCategories"`
	Release           int64                 `json:"release"`
	Checksum          string                `json:"checksum"`
	Coverage          taxonomydata.Coverage `json:"coverage"`
}

type commandOptions struct {
	name      string
	direction string
	remove    app.RemoveHintCommand
	export    bool
	review    bool
	confirm   bool
}

func run(args []string, output, diagnostics io.Writer) int {
	if len(args) == 1 && args[0] == "quality" {
		return qualityCommand(output, diagnostics)
	}
	if len(args) == 0 ||
		(args[0] != "check" && args[0] != "apply" && args[0] != "rollback" && args[0] != "remove-hint") {
		return failure(diagnostics, "использование: taxonomy check|apply|rollback|remove-hint|quality", 2)
	}
	options, code := parseCommand(args[0], args[1:], diagnostics)
	if code != 0 {
		return code
	}
	release, coverage, err := taxonomydata.Load()
	if err != nil {
		return failure(diagnostics, err.Error(), 1)
	}
	release.ExpectedVersion = options.remove.ExpectedVersion
	release.ConfirmCategoryReplacement = options.confirm
	if options.name == "apply" && release.ReplaceCategories && !options.confirm {
		return failure(diagnostics, "для замены дерева нужен --confirm-category-replacement", 2)
	}
	if options.name != "apply" && options.confirm {
		return failure(diagnostics, "подтверждение допустимо только для apply", 2)
	}
	if options.name != "check" && (options.review || options.export || options.direction != "") ||
		options.direction != "" && !options.review || options.export && options.review {
		return failure(diagnostics, "отчёт доступен в check --review", 2)
	}
	if options.name == "check" {
		return writeCheck(output, diagnostics, options, release, coverage)
	}
	return applyCommand(output, diagnostics, options, release)
}

func parseCommand(name string, args []string, diagnostics io.Writer) (commandOptions, int) {
	options := flag.NewFlagSet("taxonomy", flag.ContinueOnError)
	options.SetOutput(diagnostics)
	expected := options.Int64("expected-version", 0, "версия снимка для явного обновления после правок оператора")
	export := options.Bool("export", false, "выгрузка проверенного развёрнутого определения в JSON")
	review := options.Bool("review", false, "полный отчёт лист ↔ схема по направлениям")
	direction := options.String("direction", "", "направление отчёта")
	confirm := options.Bool("confirm-category-replacement", false, "подтверждение замены категорий")
	attribute := options.String("attribute", "", "строковый атрибут для удаления добавленной подсказки")
	dictionary := options.String("dictionary", "", "ожидаемый текущий словарь атрибута")
	previous := options.Int64("previous-version", 0, "сохранённая версия, где атрибут ещё не имел словаря")
	if err := options.Parse(args); err != nil || options.NArg() != 0 ||
		(name != "apply" && name != "remove-hint" && *expected != 0) {
		return commandOptions{}, failure(diagnostics, "неверные параметры команды taxonomy", 2)
	}
	remove := app.RemoveHintCommand{
		Attribute:       *attribute,
		Dictionary:      *dictionary,
		PreviousVersion: *previous,
		ExpectedVersion: *expected,
	}
	if !validRemoveHintOptions(name, remove) {
		return commandOptions{}, failure(diagnostics, "неверные параметры удаления подсказки", 2)
	}
	return commandOptions{
		name:      name,
		direction: *direction,
		remove:    remove,
		export:    *export,
		review:    *review,
		confirm:   *confirm,
	}, 0
}

func writeCheck(
	output, diagnostics io.Writer,
	options commandOptions,
	release domaintaxonomy.Release,
	coverage taxonomydata.Coverage,
) int {
	if options.export {
		value := bundleExport{
			Release:    release.Version,
			Checksum:   release.Checksum,
			Definition: release.Definition().CatalogSnapshot(),
		}
		if err := json.NewEncoder(output).Encode(value); err != nil {
			return 1
		}
		return 0
	}
	if options.review {
		if err := taxonomydata.WriteReview(output, release, options.direction); err != nil {
			return failure(diagnostics, err.Error(), 1)
		}
		return 0
	}
	info := bundleInfo{
		ReplaceCategories: release.ReplaceCategories,
		Release:           release.Version,
		Checksum:          release.Checksum,
		Coverage:          coverage,
	}
	if err := json.NewEncoder(output).Encode(info); err != nil {
		return 1
	}

	return 0
}

func applyCommand(
	output, diagnostics io.Writer,
	options commandOptions,
	release domaintaxonomy.Release,
) int {
	database, err := config.LoadDatabase(os.LookupEnv)
	if err != nil {
		return failure(diagnostics, "не задан корректный DATABASE_URL", 2)
	}
	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(signalCtx, commandTimeout)
	defer cancel()
	pool, err := core.OpenCommand(ctx, database.Direct(), core.Budget(database.Maintenance))
	if err != nil {
		return failure(diagnostics, "не удалось подключиться к PostgreSQL", 1)
	}
	defer pool.Close()
	moderationConfig, err := config.LoadModeration(os.LookupEnv)
	if err != nil {
		return failure(diagnostics, err.Error(), 2)
	}
	wake, closeWake := redis.CommandWorkSignal(os.Getenv("REDIS_URL"), slog.Default(), random.IDs{})
	defer closeWake()
	uow := postgres.NewUnitOfWork(pool).WithWorkSignal(wake)
	evaluator := appmoderation.NewService(uow, clock.System{}, random.IDs{}, appmoderation.Config{
		ProbationOffers: moderationConfig.ProbationOffers,
		RequireImage:    moderationConfig.RequireImage,
	})
	service := app.NewService(uow, clock.System{}, evaluator)
	if options.name == "remove-hint" {
		version, err := service.RemoveHint(ctx, options.remove)
		if err != nil {
			return failure(diagnostics, "подсказка не удалена: проверьте версию, словарь и историю", 1)
		}
		if err := json.NewEncoder(output).Encode(map[string]int64{"version": version}); err != nil {
			return 1
		}
		return 0
	}
	operation := service.Apply
	if options.name == "rollback" {
		operation = service.Rollback
	}
	result, err := operation(ctx, release)
	if err != nil {
		return releaseFailure(diagnostics, err)
	}
	if err := json.NewEncoder(output).Encode(result); err != nil {
		return 1
	}

	return 0
}

func failure(output io.Writer, message string, code int) int {
	if _, err := fmt.Fprintln(output, message); err != nil {
		return 1
	}

	return code
}

func releaseFailure(output io.Writer, err error) int {
	message := "поставка не применена: проверьте миграции, версию и изменения оператора"
	if domain, ok := errs.As(err); ok && domain.Code() != errs.Internal && domain.Code() != errs.Unavailable {
		// Причина и внешняя обёртка могут содержать реквизиты подключения; выводим только доменное сообщение.
		message = "поставка не применена: " + domain.Key() + ": " + domain.Message()
	}
	return failure(output, message, 1)
}
