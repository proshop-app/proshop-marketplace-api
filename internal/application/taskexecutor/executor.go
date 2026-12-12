// Package taskexecutor исполняет независимые полосы outbox с квотами магазинов.
package taskexecutor

import (
	"context"
	"sync"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

// Lane задаёт ёмкость вида работы и его обработчик.
// Admit может уточнить квоты и отложить взятие до возвращённого срока.
type Lane struct {
	Kind      string
	Workers   int
	PerTenant int
	Handle    func(context.Context, ports.Task) (Completion, error)
	Admit     func(ports.ClaimRequest) (ports.ClaimRequest, time.Time)
}

// Completion сохраняет предметный исход вместе с отметкой результата аренды одним запросом.
type Completion func(context.Context, ports.TaskResolution) error

// Config задаёт общий для набора полос пул и сроки. AdjustResolution уточняет повторы предметного сценария.
type Config struct {
	Database         ports.DatabaseClass
	MaxAttempts      int
	Lease            time.Duration
	HandlingTimeout  time.Duration
	StoreTimeout     time.Duration
	AdjustResolution func(ports.TaskResolution, error, time.Time) ports.TaskResolution
}

type laneState struct {
	Lane
	mu     sync.Mutex
	after  ports.ClaimCursor
	active map[ids.TenantID]int
}

// Executor заполняет свободные места по видам, а отметку каждой задачи сохраняет независимо.
type Executor struct {
	queue   ports.TaskQueue
	clock   ports.Clock
	config  Config
	kinds   []string
	lanes   map[string]*laneState
	results chan ports.TaskResult
	wg      sync.WaitGroup
}

// New подключает обработчики полос к очереди.
func New(queue ports.TaskQueue, clock ports.Clock, config Config, lanes []Lane) *Executor {
	e := &Executor{
		queue:  queue,
		clock:  clock,
		config: config,
		kinds:  make([]string, 0, len(lanes)),
		lanes:  make(map[string]*laneState, len(lanes)),
	}
	slots := 0
	for _, lane := range lanes {
		e.kinds = append(e.kinds, lane.Kind)
		e.lanes[lane.Kind] = &laneState{Lane: lane, active: make(map[ids.TenantID]int)}
		slots += lane.Workers
	}
	e.results = make(chan ports.TaskResult, slots)
	return e
}

// Handle оборачивает обработчик, результат которого достаточно отметить в очереди.
func Handle(fn func(context.Context, ports.Task) error) func(context.Context, ports.Task) (Completion, error) {
	return func(ctx context.Context, task ports.Task) (Completion, error) {
		return nil, fn(ctx, task)
	}
}

// Results сообщает об освободившемся месте после отметки результата.
func (e *Executor) Results() <-chan ports.TaskResult { return e.results }

// Wait дожидается работы после остановки Refill и отмены контекста.
func (e *Executor) Wait() { e.wg.Wait() }

// WorkKinds возвращает полосы в порядке обслуживания.
func (e *Executor) WorkKinds() []string { return append([]string(nil), e.kinds...) }

// WorkRequest связывает чтение ближайшего срока с доступными местами и допуском полосы.
func (e *Executor) WorkRequest(kind string) (ports.ClaimRequest, time.Time) {
	lane := e.lanes[kind]
	if lane == nil {
		return ports.ClaimRequest{}, time.Time{}
	}
	lane.mu.Lock()
	defer lane.mu.Unlock()
	return lane.request()
}

// Refill берёт одну пачку в пределах свободных мест полосы.
func (e *Executor) Refill(ctx context.Context, kind string) (int, bool, error) {
	lane := e.lanes[kind]
	if lane == nil {
		return 0, true, nil
	}
	lane.mu.Lock()
	defer lane.mu.Unlock()
	request, at := lane.request()
	if request.Limit == 0 || !at.IsZero() {
		return 0, true, nil
	}
	ctx = ports.WithDatabaseClass(ctx, e.config.Database)
	request.Now = e.clock.Now()
	request.LeaseUntil = request.Now.Add(e.config.Lease)
	claimCtx, cancel := ports.WithTimeout(ctx, e.clock, e.config.StoreTimeout)
	defer cancel()
	claimed, err := e.queue.Claim(claimCtx, request)
	if err != nil {
		return 0, false, err
	}
	lane.after = claimed.Next
	for _, task := range claimed.Tasks {
		lane.active[task.TenantID]++
		e.wg.Add(1)
		safego.Go("outbox.lane", func() { e.execute(ctx, lane, task) })
	}
	return len(claimed.Tasks), len(claimed.Tasks) == request.Limit, nil
}

func (l *laneState) request() (ports.ClaimRequest, time.Time) {
	limit := l.Workers
	slots := make(map[ids.TenantID]int, len(l.active))
	for tenant, count := range l.active {
		limit -= count
		slots[tenant] = l.PerTenant - count
	}
	request := ports.ClaimRequest{
		Limit:       limit,
		PerTenant:   l.PerTenant,
		Kinds:       []string{l.Kind},
		TenantSlots: slots,
		After:       l.after,
	}
	if limit > 0 && l.Admit != nil {
		return l.Admit(request)
	}
	return request, time.Time{}
}

func (e *Executor) execute(ctx context.Context, lane *laneState, task ports.Task) {
	defer e.wg.Done()
	outcome := func() ports.TaskResult {
		defer lane.release(task.TenantID)
		return e.handle(ctx, lane, task)
	}()
	select {
	case e.results <- outcome:
	case <-ctx.Done():
	}
}

func (e *Executor) handle(ctx context.Context, lane *laneState, task ports.Task) ports.TaskResult {
	var complete Completion
	err := errs.Guard(func() error {
		handling, cancel := ports.WithTimeout(ctx, e.clock, e.config.HandlingTimeout)
		defer cancel()
		var err error
		complete, err = lane.Handle(handling, task)
		return err
	})
	now := e.clock.Now()
	resolution := ports.ResolveTask(task, err, now, e.config.MaxAttempts)
	if e.config.AdjustResolution != nil {
		resolution = e.config.AdjustResolution(resolution, err, now)
	}
	reason := resolution.FailureReason
	if saved := e.save(ctx, resolution, complete); saved != nil {
		err, reason = saved, ""
	}
	return ports.TaskResult{Task: task, Err: err, FailureReason: reason, Lag: e.clock.Now().Sub(task.CreatedAt)}
}

func (l *laneState) release(tenant ids.TenantID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.active[tenant]--
	if l.active[tenant] == 0 {
		delete(l.active, tenant)
	}
}

// При остановке задача остаётся в аренде до следующего взятия.
func (e *Executor) save(ctx context.Context, resolution ports.TaskResolution, complete Completion) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	saving, cancel := ports.WithTimeout(ctx, e.clock, e.config.StoreTimeout)
	defer cancel()
	if complete != nil {
		return complete(saving, resolution)
	}
	return e.queue.Resolve(saving, []ports.TaskResolution{resolution})
}
