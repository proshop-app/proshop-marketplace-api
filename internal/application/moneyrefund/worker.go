package moneyrefund

import (
	"context"
	"sync"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

const (
	executionSlots  = 8
	projectionSlots = 4
	refundLease     = 30 * time.Second
	refundTimeout   = 12 * time.Second
)

type lane struct {
	slots  int
	after  ports.ClaimCursor
	active map[ids.TenantID]int
	handle func(context.Context, ports.Task) error
}

// Worker исполняет выплаты и доставку проекций в независимых полосах, по одному месту на магазин.
type Worker struct {
	queue       ports.TaskQueue
	clock       ports.Clock
	maxAttempts int
	lanes       map[string]*lane
	mu          sync.Mutex
	wg          sync.WaitGroup
	results     chan ports.TaskResult
}

// NewWorker разделяет выполнение выплат и доставку проекций по полосам очереди.
func NewWorker(queue ports.TaskQueue, clock ports.Clock, service *Service, maxAttempts int) *Worker {
	return &Worker{
		queue:       queue,
		clock:       clock,
		maxAttempts: maxAttempts,
		lanes: map[string]*lane{
			TaskExecute: {
				slots:  executionSlots,
				active: make(map[ids.TenantID]int),
				handle: service.Execute,
			},
			TaskProjection: {
				slots:  projectionSlots,
				active: make(map[ids.TenantID]int),
				handle: service.Project,
			},
		},
		results: make(chan ports.TaskResult, executionSlots+projectionSlots),
	}
}

// WorkKinds возвращает виды работы, принадлежащие исполнителю возвратов.
func (w *Worker) WorkKinds() []string { return []string{TaskExecute, TaskProjection} }

// Results сообщает о завершённой работе и освободившемся месте.
func (w *Worker) Results() <-chan ports.TaskResult { return w.results }

// Wait дожидается активных обработчиков при остановке.
func (w *Worker) Wait() { w.wg.Wait() }

// WorkRequest возвращает доступные слоты для чтения сроков полосы.
func (w *Worker) WorkRequest(kind string) (ports.ClaimRequest, time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.request(kind), time.Time{}
}

func (w *Worker) request(kind string) ports.ClaimRequest {
	lane := w.lanes[kind]
	slots := make(map[ids.TenantID]int, len(lane.active))
	for tenant := range lane.active {
		slots[tenant] = 0
	}
	return ports.ClaimRequest{
		After:       lane.after,
		Kinds:       []string{kind},
		Limit:       lane.slots - len(lane.active),
		PerTenant:   1,
		TenantSlots: slots,
	}
}

// Refill заполняет свободные места работой разных магазинов.
func (w *Worker) Refill(ctx context.Context, kind string) (int, bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	request := w.request(kind)
	if request.Limit == 0 {
		return 0, true, nil
	}
	request.Now = w.clock.Now()
	request.LeaseUntil = request.Now.Add(refundLease)
	claimed, err := w.queue.Claim(ctx, request)
	if err != nil {
		return 0, false, err
	}
	lane := w.lanes[kind]
	lane.after = claimed.Next
	for _, task := range claimed.Tasks {
		lane.active[task.TenantID] = 1
		w.wg.Add(1)
		safego.Go("money-refund.worker", func() { w.run(ctx, lane, task) })
	}
	return len(claimed.Tasks), len(claimed.Tasks) == request.Limit, nil
}

func (w *Worker) run(ctx context.Context, lane *lane, task ports.Task) {
	defer w.wg.Done()
	outcome := func() ports.TaskResult {
		defer w.release(lane, task.TenantID)
		return w.handle(ctx, lane, task)
	}()
	select {
	case w.results <- outcome:
	case <-ctx.Done():
	}
}

func (w *Worker) release(lane *lane, tenant ids.TenantID) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(lane.active, tenant)
}

func (w *Worker) handle(ctx context.Context, lane *lane, task ports.Task) ports.TaskResult {
	handling, cancel := context.WithTimeout(ctx, refundTimeout)
	defer cancel()
	err := errs.Guard(func() error { return lane.handle(handling, task) })
	now := w.clock.Now()
	result := ports.ResolveTask(task, err, now, w.maxAttempts)
	outcome := ports.TaskResult{
		Task:          task,
		Err:           err,
		Lag:           now.Sub(task.CreatedAt),
		FailureReason: result.FailureReason,
	}
	if ctx.Err() != nil {
		return outcome
	}
	saving, stop := context.WithTimeout(ctx, providerTimeout)
	defer stop()
	if err := w.queue.Resolve(saving, []ports.TaskResolution{result}); err != nil {
		outcome.Err, outcome.FailureReason = err, ""
	}
	return outcome
}
