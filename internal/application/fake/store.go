package fake

import (
	"context"
	"sync"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake/transaction"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	porttx "github.com/proshop-app/proshop-marketplace/internal/application/ports/transaction"
)

// Store — хранилище в памяти: UnitOfWork, очередь задач и чистка по сроку.
type Store struct {
	lanePauses map[string]time.Time
	mu         sync.Mutex
	data       *data
	// FailCommit, если задан, возвращается вместо фиксации транзакции.
	FailCommit error
}

// SetDatabaseClock задаёт часы fake-БД для проверки аренды без реального ожидания.
func (s *Store) SetDatabaseClock(clock ports.Clock) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.databaseNow = clock.Now
}

// Do выполняет fn на копии данных и фиксирует её, только если fn вернула nil.
func (s *Store) Do(ctx context.Context, fn func(ctx context.Context, tx ports.Tx) error) error {
	return transaction.Run(&s.mu, func() (*porttx.CommitHooks, error) {
		scope := &tx{data: s.data.clone()}
		if err := fn(ctx, scope); err != nil {
			return nil, err
		}
		if s.FailCommit != nil {
			return nil, s.FailCommit
		}

		s.data = scope.data
		return &scope.hooks, nil
	})
}

// ParkedEvents возвращает отравленные сообщения из зафиксированного снимка.
func (s *Store) ParkedEvents() []ports.ParkedEvent {
	var events []ports.ParkedEvent
	s.read(func(d *data) { events = d.events.ParkedEvents() })
	return events
}

func (s *Store) read(fn func(d *data)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn(s.data)
}
