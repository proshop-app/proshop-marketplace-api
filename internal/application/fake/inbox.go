package fake

import (
	"context"
	"time"
)

type inbox struct{ d *data }

func (i inbox) MarkProcessed(_ context.Context, eventID string, at time.Time) (bool, error) {
	if _, ok := i.d.processed[eventID]; ok {
		return false, nil
	}

	i.d.processed[eventID] = at

	return true, nil
}

// Processed — событие отмечено обработанным.
func (s *Store) Processed(eventID string) bool {
	var ok bool

	s.read(func(d *data) { _, ok = d.processed[eventID] })

	return ok
}
