// Package transaction управляет фиксацией снимка данных тестового хранилища.
package transaction

import (
	"sync"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports/transaction"
)

// Run фиксирует снимок под общей блокировкой и выполняет наблюдения после её освобождения.
func Run(lock *sync.Mutex, commit func() (*transaction.CommitHooks, error)) error {
	hooks, err := commitLocked(lock, commit)
	if err != nil {
		return err
	}
	hooks.Notify()
	return nil
}

func commitLocked(
	lock *sync.Mutex,
	commit func() (*transaction.CommitHooks, error),
) (*transaction.CommitHooks, error) {
	lock.Lock()
	defer lock.Unlock()

	return commit()
}
