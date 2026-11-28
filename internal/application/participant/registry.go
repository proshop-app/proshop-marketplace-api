package participant

import (
	"context"
	"errors"
	"time"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// RegistryEvent — событие platform.tenant.* с идентификатором для дедупа.
type RegistryEvent struct {
	EventID string
	Event   participant.RegistryEvent
}

// Registry ведёт зеркало реестра магазинов платформы.
type Registry struct {
	ids   ports.IDs
	uow   ports.UnitOfWork
	clock ports.Clock
}

// NewRegistry — приём событий реестра.
func NewRegistry(uow ports.UnitOfWork, clock ports.Clock, identities ports.IDs) *Registry {
	return &Registry{uow: uow, clock: clock, ids: identities}
}

// Apply применяет событие реестра. Дельта видимости закрывает выдачу при
// остановке магазина. Карточки действующего магазина обновляются отдельно.
func (r *Registry) Apply(ctx context.Context, event RegistryEvent) error {
	now := r.clock.Now()

	return r.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		fresh, err := tx.Inbox().MarkProcessed(ctx, event.EventID, now)
		if err != nil {
			return err
		}

		// Старая версия отмечала это событие, сохраняя проекции. Очистку дедуплицирует её собственный курсор.
		if event.Event.Status == participant.TenantDeleted {
			return startTenantPurge(ctx, tx, event.Event, now)
		}
		if !fresh {
			return nil
		}

		available, err := tx.TenantPurge().Available(ctx, []ids.TenantID{event.Event.TenantID})
		if err != nil || !available[event.Event.TenantID] {
			return err
		}

		tenant, err := tx.Registry().Get(ctx, event.Event.TenantID)
		changed := true
		var previous participant.TenantStatus

		switch {
		case errors.Is(err, participant.ErrTenantNotFound):
			tenant, err = participant.NewTenant(event.Event, now)
		case err == nil:
			previous = tenant.Status()
			changed, err = tenant.Apply(event.Event, now)
		}
		if err != nil {
			return err
		}

		if changed {
			if err := tx.Registry().Save(ctx, tenant); err != nil {
				return err
			}
		}

		p, err := tx.Participants().Get(ctx, tenant.ID())
		if errors.Is(err, participant.ErrNotFound) {
			return createCandidate(ctx, tx, tenant, r.ids, now)
		}
		if err != nil {
			return err
		}

		if !changed {
			return nil
		}
		if p.SyncSlug(tenant, now) {
			if err := tx.Participants().Update(ctx, p); err != nil {
				return err
			}
		}

		return scheduleRegistryChange(ctx, tx, tenant, previous, now)
	})
}

func scheduleRegistryChange(
	ctx context.Context,
	tx ports.Tx,
	tenant *participant.Tenant,
	previous participant.TenantStatus,
	now time.Time,
) error {
	active := tenant.Status() == participant.TenantActive
	if active != (previous == participant.TenantActive) {
		source := ports.ShopVisibilityRegistry
		scheduled, err := appcatalog.ScheduleShopVisibility(ctx, tx, tenant.ID(), source, active, now)
		if err != nil {
			return err
		}
		if !active {
			return tx.Outbox().Enqueue(ctx, ports.StoreCardTask(tenant.ID(), now))
		}
		if scheduled {
			return tx.Outbox().Enqueue(ctx, ports.StoreCardTask(tenant.ID(), now))
		}
	}
	if !active {
		return nil
	}
	return tx.Outbox().Enqueue(ctx, appcatalog.SyncTenantTask(tenant.ID(), now))
}
