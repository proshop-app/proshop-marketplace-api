// Package transaction управляет фиксацией снимка данных тестового хранилища.
package transaction

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports/transaction"
)

// Memory связывает репозитории рабочего снимка, его фиксацию и наблюдения.
type Memory[Scope any] struct {
	// Repositories работают с одним снимком тестового хранилища.
	Repositories Scope
	// Commit публикует снимок или возвращает ошибку фиксации.
	Commit func() error
	// Hooks содержат наблюдения, зарегистрированные в ходе операции.
	Hooks *transaction.CommitHooks
}

// Do публикует снимок и выполняет его наблюдения только при успехе операции и фиксации.
func (m Memory[Scope]) Do(ctx context.Context, fn func(context.Context, Scope) error) error {
	if err := fn(ctx, m.Repositories); err != nil {
		return err
	}
	if err := m.Commit(); err != nil {
		return err
	}

	m.Hooks.Notify()
	return nil
}
