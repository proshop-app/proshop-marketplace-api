package fake

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

// Passwords — детерминированная замена дорогого Argon2 в сценариях.
type Passwords struct{}

// Replay — результат повторного разбора сообщения.
type Replay struct {
	Events []ports.ParkedEvent
	Err    error
}

// Verify принимает только явно заданную пару тестовых данных.
func (Passwords) Verify(password, hash string) bool { return hash == "fake:"+password }

// Replay записывает переданный исходный конверт.
func (r *Replay) Replay(_ context.Context, event ports.ParkedEvent) error {
	r.Events = append(r.Events, event)
	return r.Err
}
