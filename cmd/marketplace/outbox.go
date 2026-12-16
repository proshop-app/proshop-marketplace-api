package main

import (
	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/application/messaging"
	appmoderation "github.com/proshop-app/proshop-marketplace/internal/application/moderation"
	appparticipant "github.com/proshop-app/proshop-marketplace/internal/application/participant"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/application/searchfeedback"
	appsynonyms "github.com/proshop-app/proshop-marketplace/internal/application/synonyms"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/telemetry"
)

func (s *server) buildOutbox(deps serviceDependencies, app *services) {
	cfg := s.cfg
	now := deps.clock
	background := s.store.pools.Class(ports.DatabaseBackground)
	purger := appparticipant.NewTenantPurger(deps.uow, s.store.index, now)
	exclude := []string{
		appcheckout.TaskCreateOrder,
		appcheckout.TaskExpireCreation,
		appcheckout.TaskPollOrder,
		appcheckout.TaskCancelOrder,
	}
	exclude = append(exclude, app.refundWorker.WorkKinds()...)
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
		outboxHandlers(app, searchfeedback.NewPurchases(s.store.index, now), purger),
	)
	app.indexer.SetMaintenanceSignal(func() {
		s.wake.Notify(ports.WorkHints{ports.IndexMaintenanceWork: {}})
	})
	app.indexer.SetBatchObserver(telemetry.NewOfferBatches(s.metrics))
	app.indexer.SetSkipObserver(telemetry.NewOfferIndexSkips(s.metrics))
	dispatcher.RegisterBatch(ports.TaskSyncOffer, app.indexer.HandleOfferBatch)
	dispatcher.RegisterBatch(ports.TaskModerationOfferStatus, app.statuses.HandleOfferBatch)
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

// outboxHandlers перечисляет исполнителей точечных задач.
func outboxHandlers(
	app *services,
	purchases *searchfeedback.Purchases,
	purger *appparticipant.TenantPurger,
) map[string]messaging.Handler {
	return map[string]messaging.Handler{
		ports.TaskReevaluate:                  app.moderation.HandleTask,
		appmoderation.TaskReevaluateAll:       app.moderation.HandleReevaluateAll,
		ports.TaskAllowTrusted:                app.moderation.HandleTask,
		messaging.TaskReplay:                  app.events.HandleTask,
		ports.TaskSyncOffer:                   app.indexer.HandleTask,
		ports.TaskSyncTenant:                  app.indexer.HandleTask,
		ports.TaskShopVisibility:              app.indexer.PublishShopVisibility,
		ports.TaskShopVisibilitySweep:         app.indexer.SweepShopVisibility,
		ports.TaskSearchPurchase:              purchases.Deliver,
		ports.TaskPurgeTenant:                 purger.HandleTask,
		appparticipant.TaskSyncSettings:       app.settings.HandleTask,
		ports.TaskStoreCard:                   app.participants.RefreshStoreCard,
		appreference.TaskChanged:              app.reference.HandleTask,
		appsynonyms.TaskChanged:               app.synonyms.HandleTask,
		ports.TaskPromotionPayment:            app.promotionPayments.HandleTask,
		ports.TaskModerationOfferStatus:       app.statuses.HandleTask,
		ports.TaskModerationParticipantStatus: app.statuses.HandleTask,
	}
}
