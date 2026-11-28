package main

import (
	"context"
	"log/slog"
	mathrand "math/rand/v2"
	"time"

	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
	appcart "github.com/proshop-app/proshop-marketplace/internal/application/cart"
	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	appdelivery "github.com/proshop-app/proshop-marketplace/internal/application/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/application/messaging"
	appmoderation "github.com/proshop-app/proshop-marketplace/internal/application/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/application/moderationstatus"
	appoperator "github.com/proshop-app/proshop-marketplace/internal/application/operator"
	appparticipant "github.com/proshop-app/proshop-marketplace/internal/application/participant"
	"github.com/proshop-app/proshop-marketplace/internal/application/platformguard"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	apppromotion "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/application/searchfeedback"
	appsynonyms "github.com/proshop-app/proshop-marketplace/internal/application/synonyms"
	apptaxonomy "github.com/proshop-app/proshop-marketplace/internal/application/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/domain/operator"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/clock"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/identitycache"
	infrakafka "github.com/proshop-app/proshop-marketplace/internal/infrastructure/kafka"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/password"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/platformapi"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/random"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/redis"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/referencecatalog"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/storecache"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/synonymmodel"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/telemetry"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/jobs"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/kafka"
)

type serviceDependencies struct {
	uow        ports.UnitOfWork
	clock      ports.Clock
	identities random.IDs
	tokens     ports.IdentityTokens
	upstream   *platformapi.Client
	platform   *platformguard.Client
	resyncing  *appparticipant.ResyncingPlatform
}

// promotionRandom использует math/rand/v2: ротации не нужна криптографическая случайность.
type promotionRandom struct{}

// services собирает сценарии приложения поверх хранилищ и внешних адаптеров.
func (s *server) services(ctx context.Context) (services, error) {
	deps, err := s.prepareServiceDependencies()
	if err != nil {
		return services{}, err
	}

	var app services
	if err := s.buildCatalogServices(deps, &app); err != nil {
		return services{}, err
	}
	s.buildBuyerServices(ctx, deps, &app)
	if err := s.buildModerationServices(deps, &app); err != nil {
		return services{}, err
	}
	s.buildOutbox(deps, &app)
	if err := s.buildCatalogQueries(deps, &app); err != nil {
		return services{}, err
	}
	return app, nil
}

func (s *server) prepareServiceDependencies() (serviceDependencies, error) {
	cfg := s.cfg
	now := clock.System{}
	tokens, err := s.identityTokens(
		cfg.Identity.ClientID,
		cfg.Identity.Secret,
		buyerRealm,
		cfg.Login.SessionTTL,
		identitycache.NewMappings(s.identityMappings(buyerRealm, cfg.Identity.ClientID), now),
	)
	if err != nil {
		return serviceDependencies{}, err
	}
	identities := random.IDs{}
	s.uow = postgres.NewUnitOfWorkByClass(s.store.pools).WithWorkSignal(s.wake)
	uow := storecache.NewUnitOfWork(
		s.uow,
		redis.NewStoreCardCache(s.cache, keyPrefix),
	)
	upstream := platformapi.New(platformapi.Config{
		BaseURL: cfg.Platform.URL,
		Token:   cfg.Platform.Token,
		Timeout: cfg.Platform.Timeout,
		Conns:   cfg.Platform.MaxConcurrent,
	})
	platform := platformguard.New(
		upstream,
		platformguard.Config{
			ReadTimeout:           cfg.Platform.ReadTimeout,
			StrictTimeout:         cfg.Platform.Timeout,
			CacheTTL:              cfg.Platform.CacheTTL,
			StaleTTL:              cfg.Platform.StaleTTL,
			CacheSize:             cfg.Platform.CacheSize,
			MaxConcurrent:         cfg.Platform.MaxConcurrent,
			TenantMaxConcurrent:   cfg.Platform.TenantMaxConcurrent,
			CheckoutMaxConcurrent: cfg.Platform.CheckoutMaxConcurrent,
			ReadMaxConcurrent:     cfg.Platform.ReadMaxConcurrent,
			QueueSize:             cfg.Platform.QueueSize,
			TenantQueueSize:       cfg.Platform.TenantQueueSize,
			TenantStateSize:       cfg.Platform.TenantStateSize,
			TenantIdleTTL:         cfg.Platform.TenantIdleTTL,
			FailureThreshold:      cfg.Platform.FailureThreshold,
			FailureWindow:         cfg.Platform.FailureWindow,
			FailureMinCalls:       cfg.Platform.FailureMinCalls,
			FailurePercent:        cfg.Platform.FailurePercent,
			OpenInterval:          cfg.Platform.OpenInterval,
			LogInterval:           cfg.Platform.LogInterval,
		},
		now,
		telemetry.NewPlatform(s.metrics),
		s.logger,
	)
	platform.SetServerChanged(func() {
		s.wake.NotifyLocal(ports.WorkHints{appcheckout.TaskCreateOrder: {}})
	})
	// корзина и покупка узнают об отказе участия первыми — по нему сверка настроек внеочередная
	resyncing := appparticipant.NewResyncingPlatform(platform, uow, now)
	return serviceDependencies{
		uow:        uow,
		clock:      now,
		identities: identities,
		tokens:     tokens,
		upstream:   upstream,
		platform:   platform,
		resyncing:  resyncing,
	}, nil
}

func (s *server) buildCatalogServices(deps serviceDependencies, app *services) error {
	cfg := s.cfg
	uow, now, identities := deps.uow, deps.clock, deps.identities
	platform := deps.platform
	settings := appparticipant.NewSettings(uow, platform, now, identities)
	var candidates ports.ReferenceCandidates
	if cfg.Reference.CandidatesInterval > 0 && cfg.Search.CandidatesToken != "" {
		candidateClient, err := s.store.index.Candidates(cfg.Search.CandidatesToken)
		if err != nil {
			return err
		}
		candidates = candidateClient
	}
	writer := infrakafka.NewWriter(cfg.Kafka.Brokers)
	participants := appparticipant.NewService(uow, now, identities).WithProbationOffers(cfg.Moderation.ProbationOffers)
	statuses := moderationstatus.NewService(
		uow,
		now,
		writer,
		cfg.Kafka.FullTopic(cfg.Kafka.OfferStatusTopic),
		cfg.Kafka.FullTopic(cfg.Kafka.ParticipantStatusTopic),
	)
	references := appreference.NewService(uow, now, identities, writer, appreference.Config{
		Topic: cfg.Kafka.FullTopic(cfg.Kafka.ReferenceTopic),
	})
	synonyms := s.searchSynonyms(uow, now, writer)
	models := appcatalog.NewModelKeys(
		referencecatalog.New(references),
		telemetry.NewModelKeys(s.metrics),
		cfg.ModelKeys,
	)
	indexer := appcatalog.NewIndexer(
		uow,
		s.store.index,
		now,
		indexBatch,
		postgres.NewIndexRebuildLock(s.store.sessions),
		models,
		cfg.Settings.StoreCardRefreshDelay,
	)
	app.settings = settings
	app.candidates = candidates
	app.writer = writer
	app.participants = participants
	app.statuses = statuses
	app.reference = references
	app.synonyms = synonyms
	app.indexer = indexer
	return nil
}

func (s *server) buildBuyerServices(ctx context.Context, deps serviceDependencies, app *services) {
	cfg := s.cfg
	uow, now, identities := deps.uow, deps.clock, deps.identities
	resyncing, tokens := deps.resyncing, deps.tokens
	pickups := appdelivery.NewService(uow, resyncing, redis.NewPickupCache(s.cache, keyPrefix), appdelivery.Config{
		Attempts:     cfg.Delivery.Attempts,
		TTL:          cfg.Delivery.CacheTTL,
		QuoteTimeout: cfg.Checkout.QuoteTimeout,
	})
	auth := appbuyer.NewAuth(
		uow,
		callCheck(ctx, cfg, s.logger),
		tokens,
		redis.NewLimiter(s.cache, keyPrefix),
		identities,
		now,
		appbuyer.AuthConfig{
			ChallengeTTL:  cfg.Login.ChallengeTTL,
			CheckInterval: cfg.Login.CheckInterval,
			SessionTTL:    cfg.Login.SessionTTL,
			PhoneLimit:    appbuyer.Limit(cfg.Login.PhoneLimit),
			IPLimit:       appbuyer.Limit(cfg.Login.IPLimit),
		},
	)
	carts := appcart.NewService(uow, resyncing, identities, now, cfg.Cart.TTL, cfg.Identity.EncryptionKey)
	searchBuyerKeys := searchfeedback.NewBuyerKeys(cfg.Identity.EncryptionKey)
	feedback := searchfeedback.NewFeedback(s.store.index, redis.NewLimiter(s.cache, keyPrefix), searchBuyerKeys)
	checkouts := appcheckout.NewService(
		uow,
		resyncing,
		pickups,
		carts,
		identities,
		now,
		appcheckout.Config{
			SearchBuyerKeys:  searchBuyerKeys,
			OrderCallTimeout: cfg.Platform.Timeout,
			QuoteTTL:         cfg.Checkout.QuoteTTL,
			ReturnBaseURL:    cfg.Checkout.ReturnBaseURL,
			PaymentStub:      cfg.Checkout.PaymentStub,
			CartTTL:          cfg.Cart.TTL,
			QuoteTimeout:     cfg.Checkout.QuoteTimeout,
		},
	)
	checkouts.SetActionLimiter(redis.NewLimiter(s.cache, keyPrefix))
	checkouts.SetObserver(jobs.NewCheckoutMetrics(s.logger, s.metrics))
	app.cities = appbuyer.NewCities(s.cityDetector, deps.upstream, redis.NewLimiter(s.cache, keyPrefix))
	app.buyerFeatures = appbuyer.NewFeatures(uow, s.cityDetector, pickups)
	app.directory = pickups
	app.auth = auth
	app.carts = carts
	app.checkouts = checkouts
	app.searchFeedback = feedback
	app.searchBuyerKeys = searchBuyerKeys
	app.creation = appcheckout.NewExecutor(
		postgres.NewTaskQueue(s.store.pool(ports.DatabaseOrders)).WithWorkSignal(s.wake),
		now,
		checkouts,
		deps.platform,
		cfg.Outbox.MaxAttempts,
	)
}

func (s *server) buildModerationServices(deps serviceDependencies, app *services) error {
	cfg := s.cfg
	uow, now, identities := deps.uow, deps.clock, deps.identities
	moderationMetrics := jobs.NewModerationMetrics(s.metrics)
	moderation := appmoderation.NewService(uow, now, identities, appmoderation.Config{
		Metrics:         moderationMetrics,
		ProbationOffers: cfg.Moderation.ProbationOffers,
		RequireImage:    cfg.Moderation.RequireImage,
	})
	projector := appcatalog.NewProjector(uow, now, moderation)
	registry := appparticipant.NewRegistry(uow, now, identities)
	replay := kafka.NewReplay(kafka.NewRouter(projector, registry).WithOrders(app.checkouts), cfg.Kafka.TopicPrefix)
	events := messaging.NewEvents(uow, now, replay)
	var operatorTokens ports.IdentityTokens
	if cfg.Operator.Email != "" {
		tokens, err := s.identityTokens(
			cfg.Identity.OperatorClientID,
			cfg.Identity.OperatorSecret,
			operatorRealm,
			cfg.Operator.SessionTTL,
			s.identityMappings(operatorRealm, cfg.Identity.OperatorClientID),
		)
		if err != nil {
			return err
		}
		operatorTokens = tokens
	}
	operatorAuth := appoperator.NewAuth(
		operatorTokens,
		redis.NewLimiter(s.cache, keyPrefix),
		password.Verifier{},
		identities,
		now,
		appoperator.Config{
			Principal: operator.Principal{
				ID:    cfg.Operator.Email,
				Email: cfg.Operator.Email,
				Name:  cfg.Operator.Name,
				Role:  operator.Role,
			},
			PasswordHash: cfg.Operator.PasswordHash,
			SessionTTL:   cfg.Operator.SessionTTL,
		},
	)

	app.moderationMetrics = moderationMetrics
	app.moderation = moderation
	app.projector = projector
	app.registry = registry
	app.events = events
	app.operatorAuth = operatorAuth
	app.taxonomy = apptaxonomy.NewService(uow, now, moderation)
	return nil
}

func (s *server) buildOutbox(deps serviceDependencies, app *services) {
	cfg := s.cfg
	now := deps.clock
	background := s.store.pool(ports.DatabaseBackground)
	purger := appparticipant.NewTenantPurger(deps.uow, s.store.index, now)
	exclude := []string{
		appcheckout.TaskCreateOrder,
		appcheckout.TaskExpireCreation,
		appcheckout.TaskPollOrder,
		appcheckout.TaskCancelOrder,
	}
	dispatcher := messaging.NewDispatcher(
		postgres.NewTaskQueue(background).WithWorkSignal(s.wake),
		now,
		messaging.DispatcherConfig{
			MaxAttempts: cfg.Outbox.MaxAttempts,
			// Эти обработчики продвигают одну позицию магазина или публикуют снимок без внешней версии.
			OrderedKinds:   postgres.OrderedTaskKinds,
			ExcludeKinds:   exclude,
			Batch:          cfg.Outbox.Batch,
			PerTenant:      cfg.Outbox.PerTenant,
			Lease:          cfg.Outbox.Lease,
			HandlerTimeout: outboxHandlerTimeout,
		},
		map[string]messaging.Handler{
			appmoderation.TaskReevaluate:       app.moderation.HandleTask,
			appmoderation.TaskReevaluateAll:    app.moderation.HandleReevaluateAll,
			appmoderation.TaskAllowTrusted:     app.moderation.HandleTask,
			messaging.TaskReplay:               app.events.HandleTask,
			appcatalog.TaskSyncOffer:           app.indexer.HandleTask,
			appcatalog.TaskSyncTenant:          app.indexer.HandleTask,
			appcatalog.TaskShopVisibility:      app.indexer.PublishShopVisibility,
			appcatalog.TaskShopVisibilitySweep: app.indexer.SweepShopVisibility,
			searchfeedback.TaskPurchase:        searchfeedback.NewPurchases(s.store.index, now).Deliver,
			ports.TaskPurgeTenant:              purger.HandleTask,
			appparticipant.TaskSyncSettings:    app.settings.HandleTask,
			ports.TaskStoreCard:                app.participants.RefreshStoreCard,
			appreference.TaskChanged:           app.reference.HandleTask,
			appsynonyms.TaskChanged:            app.synonyms.HandleTask,
			moderationstatus.TaskOffer:         app.statuses.HandleTask,
			moderationstatus.TaskParticipant:   app.statuses.HandleTask,
		},
	)
	app.indexer.SetMaintenanceSignal(func() {
		s.wake.Notify(ports.WorkHints{ports.IndexMaintenanceWork: {}})
	})
	app.indexer.SetBatchObserver(telemetry.NewOfferBatches(s.metrics))
	app.indexer.SetSkipObserver(telemetry.NewOfferIndexSkips(s.metrics))
	dispatcher.RegisterBatch(appcatalog.TaskSyncOffer, app.indexer.HandleOfferBatch)
	dispatcher.RegisterBatch(moderationstatus.TaskOffer, app.statuses.HandleOfferBatch)
	janitor := messaging.NewJanitor(postgres.NewRetention(background), now, messaging.RetentionPolicy{
		ProcessedEvents:    cfg.Retention.ProcessedEvents,
		PurchaseQuarantine: cfg.Retention.PurchaseQuarantine,
		ParkedEvents:       cfg.Retention.ParkedEvents,
		Challenges:         cfg.Retention.Challenges,
		Batch:              retentionBatch,
	})

	app.dispatcher = dispatcher
	app.janitor = janitor
	app.parker = messaging.NewParker(deps.uow)
}

func (s *server) buildCatalogQueries(deps serviceDependencies, app *services) error {
	cfg := s.cfg
	uow, now, identities := deps.uow, deps.clock, deps.identities
	resyncing := deps.resyncing
	features := postgres.NewCatalogFeatures(s.store.pool(ports.DatabaseRead))
	queries := appcatalog.NewQueries(uow, s.store.index, resyncing, features, features, now)
	location, err := time.LoadLocation(cfg.Promotion.Timezone)
	if err != nil {
		return err
	}
	promotions := apppromotion.NewService(uow, now, identities, s.store.index, apppromotion.Config{
		Catalog:         queries,
		Limiter:         redis.NewLimiter(s.cache, keyPrefix),
		EventsPerMinute: cfg.Promotion.EventsPerMinute,
		Location:        location,
		SearchDepth:     cfg.Promotion.SearchRelevanceDepth,
		Random:          promotionRandom{},
		Metrics:         telemetry.NewPromotion(s.metrics),
	})
	app.queries = queries
	app.promotion = promotions
	return nil
}

func (promotionRandom) IntN(n int) int {
	// #nosec G404 -- Ротация не использует криптографических секретов.
	return mathrand.IntN(n)
}

func (s *server) searchSynonyms(uow ports.UnitOfWork, now ports.Clock, writer ports.Publisher) *appsynonyms.Service {
	cfg := s.cfg
	topic := cfg.Kafka.FullTopic(appsynonyms.EventTopic)
	var validator ports.SynonymValidator
	if cfg.Reference.ReadToken != "" {
		validator = s.store.index.SynonymValidator(cfg.Reference.ReadToken)
	}
	service := appsynonyms.New(uow, now, validator, writer, topic)
	if cfg.Synonyms.ModelURL == "" {
		return service
	}
	model, err := synonymmodel.New(
		cfg.Synonyms.ModelURL,
		cfg.Synonyms.ModelToken,
		cfg.Synonyms.ModelName,
		synonymmodel.RequestTimeout,
	)
	if err != nil {
		s.logger.Error("поисковые синонимы: модель отключена", slog.Any("error", err))
		return service
	}
	return service.WithModel(model)
}
