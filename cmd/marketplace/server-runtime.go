package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	httpbuyer "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/buyer"
	httpcart "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/cart"
	httpcatalog "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog"
	httpcatalogitem "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalogitem"
	httpcheckout "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout"
	httpdelivery "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/delivery"
	httphealth "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/health"
	httpkit "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	httpmessaging "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/messaging"
	httpmoderation "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/moderation"
	httpmoderationstatus "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/moderationstatus"
	httpmoneyrefund "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/moneyrefund"
	httpoperator "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/operator"
	httporder "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/order"
	httpparticipant "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/participant"
	httppromotion "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/promotion"
	httpreference "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/reference"
	httpreturns "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/returns"
	httpsearchfeedback "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/searchfeedback"
	httpsynonyms "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/synonyms"
	httptaxonomy "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/taxonomy"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"golang.org/x/sync/errgroup"

	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/clock"
	infrakafka "github.com/proshop-app/proshop-marketplace/internal/infrastructure/kafka"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/redis"
	transport "github.com/proshop-app/proshop-marketplace/internal/interfaces/http"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/jobs"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

// run запускает HTTP, консьюмеры и фоновые циклы; первый сбой останавливает остальных.
func (s *server) run(ctx context.Context) error {
	group, groupCtx := errgroup.WithContext(ctx)
	s.shortSchedules.Refresh(groupCtx)
	loops := s.jobs()
	signalsCtx, stopSignals := context.WithCancel(context.WithoutCancel(groupCtx))
	defer stopSignals()
	supervisor := jobs.NewSupervisor(s.logger, s.metrics)
	group.Go(safego.Guard("work-signals", func() error {
		return supervisor.Run(signalsCtx, jobs.Loop{Name: "work-signals", Run: s.wake.Run})
	}))
	group.Go(safego.Guard("signal-producers", func() error {
		defer stopSignals()
		return s.runSignalProducers(groupCtx)
	}))
	for _, loop := range loops {
		group.Go(safego.Guard("job."+loop.Name, func() error { return supervisor.Run(groupCtx, loop) }))
	}
	s.logger.Info("маркетплейс запущен")
	return group.Wait()
}

// runSignalProducers дожидается фиксаций HTTP и Kafka перед остановкой доставки подсказок.
func (s *server) runSignalProducers(ctx context.Context) error {
	cfg := s.cfg
	httpServer := s.httpServer()
	group, groupCtx := errgroup.WithContext(ctx)

	group.Go(safego.Guard("http.serve", func() error {
		s.logger.Info(
			"HTTP слушает",
			slog.String("addr", cfg.HTTP.Addr),
			slog.Int("trustedProxies", cfg.HTTP.TrustedProxies),
		)

		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("HTTP: %w", err)
		}

		return nil
	}))
	group.Go(safego.Guard("http.shutdown", func() error {
		<-groupCtx.Done()

		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(groupCtx), cfg.HTTP.ShutdownTimeout)
		defer cancel()

		return httpServer.Shutdown(shutdownCtx)
	}))
	s.runConsumers(groupCtx, group)

	return group.Wait()
}

// jobs — фоновые циклы процесса; каждый работает под присмотром jobs.Supervisor.
func (s *server) jobs() []jobs.Loop {
	cfg := s.cfg
	loops := []jobs.Loop{
		{Name: "catalog-items", Run: s.publishItems},
		{Name: "city-detector", Run: s.cityDetector.Run},
		{Name: "short-schedules", Run: s.shortSchedules.Renew},
		{Name: "moderation-metrics", Run: func(ctx context.Context) error {
			interval := cfg.Moderation.MetricsInterval
			schedule := s.shortSchedules
			return s.app.moderationMetrics.Run(ctx, s.app.moderation, interval, s.logger, schedule)
		}},
		{Name: "promotion", Run: jobs.NewPromotionRunner(
			s.app.promotion,
			s.schedule("uno:marketplace:promotion", cfg.Promotion.TickInterval),
			s.logger,
			cfg.Promotion.TickInterval,
		).Run},
		{Name: "orders", Run: s.orderRecovery},
		{Name: "order-reconcile", Run: s.orderReconciliation},
		{Name: "outbox-retry-stats", Run: jobs.NewOutboxRetryStatsRunner(
			s.app.dispatcher,
			clock.System{},
			cfg.Outbox.RetryMetricsInterval,
			s.logger,
			s.metrics,
		).WithSchedule(s.shortSchedules).Run},
		{Name: "outbox-ready", Run: jobs.NewOutboxReadyRunner(
			s.app.dispatcher,
			s.shortSchedules,
			s.logger,
			s.metrics,
		).Run},
		{Name: "retention", Run: jobs.NewRetentionRunner(s.app.janitor, cfg.Retention.Interval, s.logger).
			WithSchedule(s.schedule("retention", cfg.Retention.Interval)).Run},
	}
	loops = append(loops, s.workJobs()...)
	return append(loops, s.scheduledJobs()...)
}

// scheduledJobs — циклы с общим владельцем интервала на все реплики.
func (s *server) scheduledJobs() []jobs.Loop {
	cfg := s.cfg
	loops := []jobs.Loop{
		{Name: "settings-sync", Run: jobs.NewSettingsSyncRunner(
			s.app.settings,
			cfg.Settings.SyncInterval,
			s.logger,
			s.metrics,
		).WithSchedule(s.schedule("settings-sync", cfg.Settings.SyncInterval)).Run},
		{Name: "reference-stats", Run: jobs.NewReferenceStatsRunner(
			s.app.reference,
			referenceStatsInterval,
			s.logger,
			s.metrics,
		).WithSchedule(s.shortSchedules).Run},
	}
	if s.app.candidates != nil {
		interval := cfg.Reference.CandidatesInterval
		runner := jobs.NewReferenceCandidatesRunner(s.app.reference, s.app.candidates, interval, s.logger, s.metrics)
		loops = append(loops, jobs.Loop{
			Name: "reference-candidates",
			Run:  runner.WithSchedule(s.schedule("reference-candidates", interval)).Run,
		})
	}
	if interval := cfg.Synonyms.Interval; interval > 0 {
		schedule := s.schedule("reference-search-synonyms", interval)
		runner := jobs.NewReferenceSynonymsRunner(s.app.synonyms, schedule, interval, s.logger, s.metrics)
		loops = append(loops, jobs.Loop{Name: "reference-search-synonyms", Run: runner.Run})
	}
	return loops
}

// schedule — общий владелец интервала: работу выполняет одна реплика.
func (s *server) schedule(name string, interval time.Duration) *postgres.ScheduledWork {
	return postgres.NewScheduledWork(s.store.pools.Class(ports.DatabaseBackground), s.store.sessions, name, interval)
}

// orderRecovery — восстановление покупок: проход за интервал делает одна реплика установки,
// работа без класса идёт в фоновый пул.
func (s *server) orderRecovery(ctx context.Context) error {
	interval := s.cfg.Checkout.OrdersInterval
	schedule := s.shortSchedules
	return jobs.NewOrdersRunner(s.app.checkouts, interval, s.logger).WithSchedule(schedule).Run(ctx)
}

// orderReconciliation — суточная сверка статусов заказов; работа без класса идёт в фоновый пул.
func (s *server) orderReconciliation(ctx context.Context) error {
	schedule := s.schedule("order-reconcile", jobs.OrderReconcileInterval)
	return jobs.NewOrderReconcileRunner(s.app.checkouts, schedule, s.logger, s.metrics).Run(ctx)
}

// httpServer — HTTP с маршрутами маркетплейса и проверками зависимостей.
func (s *server) httpServer() *http.Server {
	cfg := s.cfg
	return &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           transport.NewHandler(s.httpDependencies()),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      cfg.HTTP.RequestTimeout + 5*time.Second,
		IdleTimeout:       2 * time.Minute,
	}
}

func (s *server) httpDependencies() transport.Deps {
	cfg := s.cfg
	deps := transport.Deps{
		Budget: httpkit.Budget{
			RequestTimeout:         cfg.HTTP.RequestTimeout,
			ReferenceImportTimeout: cfg.HTTP.ReferenceImportTimeout,
		},
		ServerAPIToken:     cfg.Promotion.ServerAPIToken,
		ReferenceReadToken: cfg.Reference.ReadToken,
		Registerer:         s.metrics,
		Logger:             s.logger,
		Health: httphealth.Dependencies{
			Checks:  s.httpChecks(),
			Metrics: promhttp.HandlerFor(s.metrics, promhttp.HandlerOpts{}),
		},
	}
	s.bindBuyerHTTP(&deps)
	s.bindCatalogHTTP(&deps)
	s.bindOperatorHTTP(&deps)
	return deps
}

func (s *server) bindBuyerHTTP(deps *transport.Deps) {
	cfg := s.cfg
	deps.Buyer = httpbuyer.Dependencies{
		Features:       s.app.buyerFeatures,
		Presentation:   s.app.queries,
		Auth:           s.app.auth,
		TrustedProxies: cfg.HTTP.TrustedProxies,
	}
	deps.Cart = httpcart.Dependencies{Scenarios: s.app.carts}
	deps.Checkout = httpcheckout.Dependencies{Scenarios: s.app.checkouts}
	deps.Order = httporder.Dependencies{Scenarios: s.app.checkouts}
	deps.Delivery = httpdelivery.Dependencies{
		Cities:         s.app.cities,
		Directory:      s.app.directory,
		Checkouts:      s.app.checkouts,
		TrustedProxies: cfg.HTTP.TrustedProxies,
	}
	deps.Returns = httpreturns.Dependencies{
		Access:  s.app.auth,
		Service: s.app.returns,
	}
	deps.MoneyRefund = httpmoneyrefund.Dependencies{Service: s.app.moneyRefunds}
}

func (s *server) bindCatalogHTTP(deps *transport.Deps) {
	cfg := s.cfg
	source := postgres.NewItemContentSource(s.store.pools.Class(ports.DatabaseWrite))
	itemContentCopy := catalogitem.NewContentCopy(source)
	itemContentCopy.SetVariantSources(source, cfg.Search.Token)

	deps.Catalog = httpcatalog.Dependencies{Queries: s.app.queries}
	deps.CatalogItem = httpcatalogitem.Dependencies{
		Operator:    s.app.itemOperator,
		ContentCopy: itemContentCopy,
	}
	deps.ModerationStatus = httpmoderationstatus.Dependencies{Service: s.app.statuses}
	deps.Participant = httpparticipant.Dependencies{
		BuyerFeatures: s.app.buyerFeatures,
		Service:       s.app.participants,
	}
	deps.Promotion = httppromotion.Dependencies{
		Service:        s.app.promotion,
		Stores:         s.app.promotedStores,
		Banners:        s.app.promotedBanners,
		Presentation:   s.app.queries,
		TrustedProxies: cfg.HTTP.TrustedProxies,
	}
	deps.SearchFeedback = httpsearchfeedback.Dependencies{
		Feedback:       s.app.searchFeedback,
		Keys:           s.app.searchBuyerKeys,
		Auth:           s.app.auth,
		TrustedProxies: cfg.HTTP.TrustedProxies,
	}
	deps.Taxonomy = httptaxonomy.Dependencies{
		Service: s.app.taxonomy,
		Catalog: s.app.queries,
	}
}

func (s *server) bindOperatorHTTP(deps *transport.Deps) {
	cfg := s.cfg
	deps.Operator = httpoperator.Dependencies{
		Token:          cfg.Operator.Token,
		Auth:           s.app.operatorAuth,
		Updates:        s.app.operatorUpdates,
		Events:         s.app.events,
		Origin:         cfg.Operator.Origin,
		TrustedProxies: cfg.HTTP.TrustedProxies,
	}
	deps.Moderation = httpmoderation.Dependencies{Service: s.app.moderation}
	deps.Messaging = httpmessaging.Dependencies{Dispatcher: s.app.dispatcher}
	deps.Reference = httpreference.Dependencies{
		Service: s.app.reference,
		Intake: appreference.NewCandidateIntake(
			s.app.reference,
			redis.NewLimiter(s.cache, keyPrefix),
		),
	}
	deps.Synonyms = httpsynonyms.Dependencies{Service: s.app.synonyms}
}

func (s *server) httpChecks() []httphealth.Check {
	// Готовность требует только PostgreSQL: без поиска корзина, оформление, заказы и
	// приём событий работают, а выдача отвечает unavailable.
	return []httphealth.Check{
		{Name: "postgres", Probe: s.store.pools.Ping},
		{Name: "search", Optional: true, Probe: s.store.index.Ping},
		{Name: "redis", Optional: true, Probe: func(ctx context.Context) error { return s.cache.Ping(ctx).Err() }},
		{
			Name:     "kafka",
			Optional: true,
			Probe:    func(ctx context.Context) error { return infrakafka.Ping(ctx, s.cfg.Kafka.Brokers) },
		},
	}
}
