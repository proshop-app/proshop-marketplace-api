package fake

import (
	"context"
	"slices"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake/transaction"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

// OutboxRows возвращает копию очереди для проверки сценариев.
func (s *Store) OutboxRows() []transaction.OutboxRow {
	var rows []transaction.OutboxRow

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
	return transaction.Claim(s.data.outbox, request), nil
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

// TasksOf — задачи взятия для проверок тестов, где курсор круга не важен.
func TasksOf(result ports.ClaimResult, err error) ([]ports.Task, error) {
	return result.Tasks, err
}
