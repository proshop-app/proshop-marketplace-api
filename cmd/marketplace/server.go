package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	goredis "github.com/redis/go-redis/v9"

	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
	appcart "github.com/proshop-app/proshop-marketplace/internal/application/cart"
	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	appdelivery "github.com/proshop-app/proshop-marketplace/internal/application/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/application/messaging"
	appmoderation "github.com/proshop-app/proshop-marketplace/internal/application/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/application/moderationstatus"
	apprefund "github.com/proshop-app/proshop-marketplace/internal/application/moneyrefund"
	appoperator "github.com/proshop-app/proshop-marketplace/internal/application/operator"
	appparticipant "github.com/proshop-app/proshop-marketplace/internal/application/participant"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	apppromotion "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	appreturns "github.com/proshop-app/proshop-marketplace/internal/application/returns"
	"github.com/proshop-app/proshop-marketplace/internal/application/searchfeedback"
	appsynonyms "github.com/proshop-app/proshop-marketplace/internal/application/synonyms"
	"github.com/proshop-app/proshop-marketplace/internal/application/taskexecutor"
	apptaxonomy "github.com/proshop-app/proshop-marketplace/internal/application/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/config"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/clock"
	infrakafka "github.com/proshop-app/proshop-marketplace/internal/infrastructure/kafka"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/localgeoip"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/password"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/random"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/redis"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/telemetry"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/jobs"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

// referenceStatsInterval — как часто обновлять метрики ревизии и очереди кандидатов реестра.
const (
	referenceStatsInterval = time.Minute
)

// searchLaneKinds — виды, которые зовут proshop-search. Их выполняет отдельная полоса общего
// цикла outbox: своего опроса очереди у неё нет, а подтверждённый отказ поиска ставит паузу всем.
var searchLaneKinds = []string{
	ports.TaskSyncOffer,
	ports.TaskSyncTenant,
	ports.TaskShopVisibilitySweep,
	ports.TaskPurgeTenant,
	ports.TaskSearchPurchase,
}

// services — сценарии приложения процесса.
type services struct {
	moneyRefunds   *apprefund.Service
	refundWorker   *taskexecutor.Executor
	itemOperator   *catalogitem.Operator
	itemProjection *appcatalog.ItemProjection
	cities         *appbuyer.Cities
	statuses       *moderationstatus.Service
	buyerFeatures  *appbuyer.Features

	promotion         *apppromotion.Service
	promotionPayments *apppromotion.Payments
	promotedStores    *apppromotion.StoreRow
	promotedBanners   *apppromotion.BannerBoard
	moderationMetrics *jobs.ModerationMetrics
	moderation        *appmoderation.Service
	operatorUpdates   *appoperator.Updates
	operatorAuth      *appoperator.Auth
	events            *messaging.Events
	taxonomy          *apptaxonomy.Service
	projector         *appcatalog.Projector
	indexer           *appcatalog.Indexer
	queries           *appcatalog.Queries
	participants      *appparticipant.Service
	registry          *appparticipant.Registry
	settings          *appparticipant.Settings
	auth              *appbuyer.Auth
	carts             *appcart.Service
	directory         *appdelivery.Service
	checkouts         *appcheckout.Service
	returns           *appreturns.Service
	searchFeedback    *searchfeedback.Feedback
	searchBuyerKeys   *searchfeedback.BuyerKeys
	dispatcher        *messaging.Dispatcher
	creation          *appcheckout.Executor
	janitor           *messaging.Janitor
	parker            *messaging.Parker
	reference         *appreference.Service
	synonyms          *appsynonyms.Service
	candidates        ports.ReferenceCandidates
	// writer публикует события площадки; закрывается после остановки разбора outbox
	writer *infrakafka.Writer
}

// server — процесс маркетплейса: хранилища, сценарии и метрики.
type server struct {
	cityDetector   *localgeoip.Detector
	cfg            config.Config
	logger         *slog.Logger
	store          *storage
	cache          *goredis.Client
	metrics        *prometheus.Registry
	wake           *redis.WorkSignals
	shortSchedules *jobs.ShortSchedules
	uow            *postgres.UnitOfWork
	app            services
}

// serve — HTTP, консьюмер Kafka и фоновые задачи до сигнала остановки.
func serve(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if cfg.Operator.PasswordHash != "" {
		if err := password.Validate(cfg.Operator.PasswordHash); err != nil {
			return err
		}
	}
	if err := checkOutboxLease(cfg.Outbox); err != nil {
		return err
	}
	store, err := openStorage(ctx, cfg)
	if err != nil {
		return err
	}
	defer store.close()

	cache, err := redis.NewClient(cfg.Redis.URL)
	if err != nil {
		return err
	}
	defer func() { _ = cache.Close() }()
	s := &server{cfg: cfg, logger: logger, store: store, cache: cache, metrics: telemetry.NewRegistry()}
	s.wake = redis.NewWorkSignals(cache, logger, string(random.IDs{}.NewUUID()))
	s.shortSchedules = jobs.NewShortSchedules(
		postgres.NewLeases(s.store.pools.Class(ports.DatabaseBackground)),
		string(random.IDs{}.NewUUID()),
		clock.System{},
		s.logger,
	)
	safego.SetReporter(telemetry.NewGoroutinePanics(s.metrics, logger))
	s.cityDetector, err = localgeoip.New(cfg.City.Path, cfg.City.DevClientIP, logger, s.metrics)
	if err != nil {
		return err
	}
	defer func() { _ = s.cityDetector.Close() }()
	s.app, err = s.services(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = s.app.writer.Close() }()

	if err := s.app.queries.RefreshTaxonomyDisplay(ctx, s.uow.TaxonomyDisplay); err != nil {
		return fmt.Errorf("снимок отображения таксономии: %w", err)
	}
	return s.run(ctx)
}
