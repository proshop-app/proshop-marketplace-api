// Package fake содержит фикстуры и реализации портов в памяти для тестов.
package fake

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake/clock"
)

// Clock — управляемые часы тестового сценария с общим временем для его портов.
type Clock struct {
	clock.Timeline
}

// NewClock создаёт часы со стартовым временем now.
func NewClock(now time.Time) *Clock {
	return &Clock{Timeline: clock.NewTimeline(now)}
}

// Scheduler возвращает расписание, связанное с этими часами.
func (c *Clock) Scheduler() *clock.Scheduler {
	return &clock.Scheduler{Timeline: &c.Timeline}
}
