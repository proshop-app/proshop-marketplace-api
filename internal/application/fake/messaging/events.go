// Package messaging содержит хранилища сообщений для тестовых транзакций.
package messaging

import (
	"context"
	"maps"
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

// Events хранит события и решения в снимке тестовой транзакции.
type Events struct {
	parked       map[parkedKey]ports.ParkedEvent
	decisions    map[string]ports.EventDecision
	nextParkedID int64
}

// NewEvents создаёт пустой снимок событий.
func NewEvents() Events {
	return Events{
		parked:    make(map[parkedKey]ports.ParkedEvent),
		decisions: make(map[string]ports.EventDecision),
	}
}

// Clone копирует записи и счётчик событий для новой транзакции.
func (p *Events) Clone() Events {
	return Events{
		parked:       maps.Clone(p.parked),
		decisions:    maps.Clone(p.decisions),
		nextParkedID: p.nextParkedID,
	}
}

// Park сохраняет первое сообщение с данным положением в журнале.
func (p *Events) Park(_ context.Context, event ports.ParkedEvent) error {
	key := parkedKey{event.Topic, event.Partition, event.Offset}
	if _, ok := p.parked[key]; !ok {
		event.Control.Status = "parked"
		event.Control.Version = 1
		p.nextParkedID++
		event.Control.ID = p.nextParkedID
		event.Control.UpdatedAt = event.ParkedAt
		p.parked[key] = event
	}

	return nil
}

// Get возвращает запись по её внутреннему идентификатору.
func (p *Events) Get(_ context.Context, id int64) (ports.ParkedEvent, error) {
	for _, value := range p.parked {
		if value.Control.ID == id {
			return value, nil
		}
	}
	return ports.ParkedEvent{}, event.ErrNotFound
}

// List возвращает страницу событий и число записей, прошедших фильтр.
func (p *Events) List(_ context.Context, f ports.EventFilter) ([]ports.ParkedEvent, int, error) {
	items := []ports.ParkedEvent{}
	for _, value := range p.parked {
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

// Update обновляет событие при совпадении версии и исходного состояния.
func (p *Events) Update(_ context.Context, aggregate *event.Event, failure string, attempts int) error {
	for key, value := range p.parked {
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
		p.parked[key] = value
		aggregate.MarkSaved()
		return nil
	}
	return event.ErrConflict
}

// Decision читает ключ под общей блокировкой транзакции Store.
func (p *Events) Decision(_ context.Context, key string, now time.Time) (ports.EventDecision, bool, error) {
	value, ok := p.decisions[key]
	return value, ok && now.Before(value.ExpiresAt), nil
}

// SaveDecision фиксирует снимок вместе с решением.
func (p *Events) SaveDecision(_ context.Context, key string, decision ports.EventDecision) error {
	p.decisions[key] = decision
	return nil
}

// ParkedEvents возвращает отравленные сообщения в порядке позиций.
func (p *Events) ParkedEvents() []ports.ParkedEvent {
	var events []ports.ParkedEvent
	for _, event := range p.parked {
		events = append(events, event)
	}
	sort.Slice(events, func(i, j int) bool { return events[i].Offset < events[j].Offset })
	return events
}

// PurgeResolved удаляет разрешённые события старше указанного срока.
func (p *Events) PurgeResolved(before time.Time) int64 {
	var count int64
	for key, event := range p.parked {
		if event.Control.Status == "resolved" && event.Control.UpdatedAt.Before(before) {
			delete(p.parked, key)
			count++
		}
	}
	return count
}
