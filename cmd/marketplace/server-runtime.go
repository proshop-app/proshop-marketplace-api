package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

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
	// Готовность требует только PostgreSQL: без поиска корзина, оформление, заказы и
	// приём событий работают, а выдача отвечает unavailable.
	checks := []transport.Check{
		{Name: "postgres", Probe: s.store.pools.Ping},
		{Name: "search", Optional: true, Probe: s.store.index.Ping},
		{Name: "redis", Optional: true, Probe: func(ctx context.Context) error { return s.cache.Ping(ctx).Err() }},
		{
			Name:     "kafka",
			Optional: true,
			Probe:    func(ctx context.Context) error { return infrakafka.Ping(ctx, cfg.Kafka.Brokers) },
		},
	}
	source := postgres.NewItemContentSource(s.store.pools.Class(ports.DatabaseWrite), cfg.Images)
	itemContentCopy := catalogitem.NewContentCopy(source)
	itemContentCopy.SetVariantSources(source, cfg.Search.Token)
	handler := transport.NewHandler(transport.Deps{
		RequestTimeout:         cfg.HTTP.RequestTimeout,
		ReferenceImportTimeout: cfg.HTTP.ReferenceImportTimeout,
		Statuses:               s.app.statuses,
		Features:               s.app.buyerFeatures,
		Cities:                 s.app.cities,
		Promotion:              s.app.promotion,
		ServerAPIToken:         cfg.Promotion.ServerAPIToken,
		Moderation:             s.app.moderation,
		Taxonomy:               s.app.taxonomy,
		Items:                  s.app.itemOperator,
		ItemContentCopy:        itemContentCopy,
		Catalog:                s.app.queries,
		SearchFeedback:         s.app.searchFeedback,
		SearchBuyerKeys:        s.app.searchBuyerKeys,
		Participants:           s.app.participants,
		Auth:                   s.app.auth,
		Carts:                  s.app.carts,
		Directory:              s.app.directory,
		Checkouts:              s.app.checkouts,
		Returns:                s.app.returns,
		MoneyRefunds:           s.app.moneyRefunds,
		Reference:              s.app.reference,
		CandidateIntake: appreference.NewCandidateIntake(
			s.app.reference,
			redis.NewLimiter(s.cache, keyPrefix),
		),
		Synonyms:      s.app.synonyms,
		OperatorToken: cfg.Operator.Token,
		// Снимки и списки реестра открывает отдельный токен читателя.
		ReferenceReadToken: cfg.Reference.ReadToken,
		OperatorAuth:       s.app.operatorAuth,
		OperatorUpdates:    s.app.operatorUpdates,
		Events:             s.app.events,
		Dispatcher:         s.app.dispatcher,
		OperatorOrigin:     cfg.Operator.Origin,
		TrustedProxies:     cfg.HTTP.TrustedProxies,
		Checks:             checks,
		Metrics:            promhttp.HandlerFor(s.metrics, promhttp.HandlerOpts{}),
		Registerer:         s.metrics,
		Logger:             s.logger,
	})

	return &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      cfg.HTTP.RequestTimeout + 5*time.Second,
		IdleTimeout:       2 * time.Minute,
	}
}
