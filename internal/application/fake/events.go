package fake

import (
	"context"
	"sort"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/event"
)

type parkedKey struct {
	topic     string
	partition int
	offset    int64
}

type parked struct{ d *data }

func (p parked) Park(_ context.Context, event ports.ParkedEvent) error {
	key := parkedKey{event.Topic, event.Partition, event.Offset}
	if _, ok := p.d.parked[key]; !ok {
		event.Control.Status = "parked"
		event.Control.Version = 1
		p.d.nextParkedID++
		event.Control.ID = p.d.nextParkedID
		event.Control.UpdatedAt = event.ParkedAt
		p.d.parked[key] = event
	}

	return nil
}

func (p parked) Get(_ context.Context, id int64) (ports.ParkedEvent, error) {
	for _, value := range p.d.parked {
		if value.Control.ID == id {
			return value, nil
		}
	}
	return ports.ParkedEvent{}, event.ErrNotFound
}

func (p parked) List(_ context.Context, f ports.EventFilter) ([]ports.ParkedEvent, int, error) {
	items := []ports.ParkedEvent{}
	for _, value := range p.d.parked {
		if (f.TenantID == "" || f.TenantID == value.TenantID) &&
			(f.Status == "" || f.Status == value.Control.Status) &&
			(f.Topic == "" || f.Topic == value.Topic) && (f.Reason == "" || f.Reason == value.Reason) {
			items = append(items, value)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Control.ID > items[j].Control.ID })
	total := len(items)
	start := min(total, f.Offset)
	return items[start:min(total, start+f.Limit)], total, nil
}

func (p parked) Update(_ context.Context, aggregate *event.Event, failure string, attempts int) error {
	for key, value := range p.d.parked {
		if value.Control.ID != aggregate.State().ID {
			continue
		}
		if value.Control.Version != aggregate.Origin().Version || value.Control.Status != aggregate.Origin().Status {
			return event.ErrConflict
		}
		value.Control = aggregate.State()
		if aggregate.Origin().Status == event.Queued {
			value.Attempts += attempts
			value.Error = failure
		}
		p.d.parked[key] = value
		aggregate.MarkSaved()
		return nil
	}
	return event.ErrConflict
}

// Decision читает ключ под общей блокировкой транзакции Store.
func (p parked) Decision(_ context.Context, key string, now time.Time) (ports.EventDecision, bool, error) {
	value, ok := p.d.decisions[key]
	return value, ok && now.Before(value.ExpiresAt), nil
}

// SaveDecision фиксирует снимок вместе с решением.
func (p parked) SaveDecision(_ context.Context, key string, decision ports.EventDecision) error {
	p.d.decisions[key] = decision
	return nil
}

// ParkedEvents — отравленные сообщения.
func (s *Store) ParkedEvents() []ports.ParkedEvent {
	var events []ports.ParkedEvent

	s.read(func(d *data) {
		for _, event := range d.parked {
			events = append(events, event)
		}
	})

	sort.Slice(events, func(i, j int) bool { return events[i].Offset < events[j].Offset })

	return events
}
