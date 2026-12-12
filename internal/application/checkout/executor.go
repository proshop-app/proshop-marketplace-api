package checkout

import (
	"errors"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/application/taskexecutor"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
)

// Ограничения пула и сроков независимого исполнителя оформления.
const (
	// CreationWorkers и CreationPerTenant оставляют свободные места для других магазинов.
	CreationWorkers   = 16
	CreationPerTenant = 2
	// DeadlineWorkers закрывают ожидание независимо от занятых HTTP-вызовами мест.
	DeadlineWorkers     = 4
	CreationCallTimeout = 5 * time.Second
	creationLeaseSlack  = 100 * time.Millisecond
	// taskStoreBudget — записи обработчика вне вызова магазина под его сроком: захват группы,
	// итог, возврат в корзину, повторы конфликта версии.
	taskStoreBudget = 5 * time.Second
	// Аренда от начала взятия покрывает взятие, обработчик, сохранение ответа без отмены
	// и отметку задачи (5 + 15 + 3 + 5 секунд в худшем случае).
	taskLease       = 2 * (2*CreationCallTimeout + taskStoreBudget)
	PollWorkers     = 4
	PollPerTenant   = 1
	CancelWorkers   = 4
	CancelPerTenant = 1
	// ExecutorSlots — все места полос; каждое держит не больше одного соединения
	// базы за раз: транзакции короткие, вызов магазина идёт вне транзакции.
	ExecutorSlots = CreationWorkers + DeadlineWorkers + PollWorkers + CancelWorkers
)

// Executor исполняет создание, закрытие срока, отмену и сверку заказов.
type Executor = taskexecutor.Executor

// NewExecutor выделяет оформлению отдельный пул базы и полосы outbox.
func NewExecutor(
	queue ports.TaskQueue,
	clock ports.Clock,
	service *Service,
	gate ports.PlatformServerGate,
	maxAttempts int,
) *Executor {
	handle := taskexecutor.Handle(service.HandleOrderTask)
	config := taskexecutor.Config{
		Database:         ports.DatabaseOrders,
		MaxAttempts:      maxAttempts,
		Lease:            taskLease,
		HandlingTimeout:  2*service.orderCallBudget() + taskStoreBudget,
		StoreTimeout:     taskStoreBudget,
		AdjustResolution: orderResolution,
	}
	lanes := []taskexecutor.Lane{
		{Kind: TaskExpireCreation, Workers: DeadlineWorkers, PerTenant: DeadlineWorkers, Handle: handle},
		{Kind: TaskCancelOrder, Workers: CancelWorkers, PerTenant: CancelPerTenant, Handle: handle},
		{Kind: TaskPollOrder, Workers: PollWorkers, PerTenant: PollPerTenant, Handle: handle},
		{
			Kind:      TaskCreateOrder,
			Workers:   CreationWorkers,
			PerTenant: CreationPerTenant,
			Handle:    handle,
			Admit: func(request ports.ClaimRequest) (ports.ClaimRequest, time.Time) {
				return admitCreation(request, gate)
			},
		},
	}
	return taskexecutor.New(queue, clock, config, lanes)
}

func admitCreation(request ports.ClaimRequest, gate ports.PlatformServerGate) (ports.ClaimRequest, time.Time) {
	if gate == nil {
		return request, time.Time{}
	}
	state := gate.ServerState()
	if state == ports.PlatformServerBlocked {
		at := gate.ServerWorkAt()
		if at.IsZero() {
			request.Limit = 0
		}
		return request, at
	}
	probe := state == ports.PlatformServerProbe
	if probe {
		// Активная задача может ещё не дойти до HTTP и не занять пробу в ограждении.
		if request.Limit < CreationWorkers {
			request.Limit = 0
			return request, time.Time{}
		}
		request.Limit = 1
	}
	preferRecent, excluded := gate.CreationCandidates(probe)
	request.PreferRecent = preferRecent
	if probe {
		for _, tenant := range excluded {
			request.TenantSlots[tenant] = 0
		}
	} else if preferRecent {
		// Пока ищем отвечающие магазины, второе место уже занятого магазина
		// используем только при отсутствии свежего кандидата.
		request.DeprioritizedTenants = excluded
		for tenant := range request.TenantSlots {
			request.DeprioritizedTenants = append(request.DeprioritizedTenants, tenant)
		}
	}
	return request, time.Time{}
}

// Ожидание подтверждения магазина продлевает срок задачи без карантина.
func orderResolution(resolution ports.TaskResolution, err error, now time.Time) ports.TaskResolution {
	if CreationPending(err) {
		resolution.FailureReason = ""
		next := now.Add(checkout.CreationRetryDelay)
		var pending *creationPendingUntil
		if errors.As(err, &pending) {
			next = pending.at
		}
		resolution.NextAt = &next
	}
	// Отказ размыкателя: до его допуска повтор получит тот же отказ — откладываем, а не крутим.
	var rejected *ports.PlatformRejected
	if errors.As(err, &rejected) && resolution.NextAt != nil && resolution.NextAt.Before(rejected.NotBefore) {
		resolution.NextAt = &rejected.NotBefore
	}
	return resolution
}
