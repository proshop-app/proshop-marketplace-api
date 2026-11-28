package fake

import (
	"context"
	"slices"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// OutboxRow — задача outbox в памяти.
type OutboxRow struct {
	UnknownFailures int
	FailedAt        *time.Time
	FailureReason   string
	ID              int64
	Kind            string
	TenantID        ids.TenantID
	DedupKey        string
	Payload         []byte
	Attempts        int
	NextAt          time.Time
	DoneAt          *time.Time
	LastError       string
	CreatedAt       time.Time
}

// OutboxRows возвращает копию очереди для проверки сценариев.
func (s *Store) OutboxRows() []OutboxRow {
	var rows []OutboxRow

	s.read(func(d *data) { rows = append(rows, d.outbox...) })

	return rows
}

// Claim повторяет обход взятия в PostgreSQL: полосы «вид × магазин» по кругу от курсора, не больше
// ports.ClaimLaneVisits посещений на вид; полоса готова, только если отдаёт задачу.
func (s *Store) Claim(_ context.Context, request ports.ClaimRequest) (ports.ClaimResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.lanePauses[request.Gate.Key].After(request.Now) {
		request.ExcludeKinds = slices.Concat(request.ExcludeKinds, request.Gate.Kinds)
	}
	walk := claimWalk{request: request, rows: s.data.outbox}
	kinds := walk.kinds()
	if len(kinds) == 0 {
		return ports.ClaimResult{Next: request.After}, nil
	}
	for _, kind := range kinds {
		walk.visit(kind)
	}
	tasks := walk.take()
	taken := make(map[int64]int, len(tasks))
	for n := range tasks {
		taken[tasks[n].ID] = n
	}
	for n := range s.data.outbox {
		if len(taken) == 0 {
			break
		}
		row := &s.data.outbox[n]
		index, claimed := taken[row.ID]
		if claimed {
			row.Attempts++
			row.NextAt = request.LeaseUntil
			tasks[index].Attempts = row.Attempts
			delete(taken, row.ID)
		}
	}
	return ports.ClaimResult{
		Tasks: tasks,
		Next:  walk.next(),
	}, nil
}

// Complete отмечает задачу выполненной.
func (s *Store) Complete(_ context.Context, id int64, attempts int, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.data.outbox {
		row := &s.data.outbox[i]
		if row.ID == id && row.Attempts == attempts && attempts > 0 && row.DoneAt == nil && row.FailedAt == nil {
			row.DoneAt = &at
			row.LastError = ""

			return nil
		}
	}

	return ports.ErrTaskClaimConflict
}

// Retry откладывает задачу.
func (s *Store) Retry(_ context.Context, id int64, attempts int, nextAt time.Time, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.data.outbox {
		row := &s.data.outbox[i]
		if row.ID == id && row.Attempts == attempts && attempts > 0 && row.DoneAt == nil && row.FailedAt == nil {
			row.NextAt = nextAt
			row.LastError = reason

			return nil
		}
	}

	return ports.ErrTaskClaimConflict
}
