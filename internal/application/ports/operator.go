package ports

import "context"

// PasswordVerifier проверяет пароль по Argon2id-хешу из конфигурации.
type PasswordVerifier interface {
	Verify(password, hash string) bool
}

// EventReplay повторно разбирает исходный конверт с прежним ключом дедупликации.
type EventReplay interface {
	Replay(ctx context.Context, event ParkedEvent) error
}
