package fake

import (
	"context"
	"time"
)

type lease struct {
	holder string
	until  time.Time
}

// Acquire берёт аренду, если она свободна, истекла или уже у holder.
func (s *Store) Acquire(_ context.Context, name, holder string, ttl time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	if current, ok := s.data.leases[name]; ok && current.holder != holder && current.until.After(now) {
		return false, nil
	}

	s.data.leases[name] = lease{holder: holder, until: now.Add(ttl)}

	return true, nil
}

// Release отпускает аренду holder.
func (s *Store) Release(_ context.Context, name, holder string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if current, ok := s.data.leases[name]; ok && current.holder == holder {
		delete(s.data.leases, name)
	}

	return nil
}
