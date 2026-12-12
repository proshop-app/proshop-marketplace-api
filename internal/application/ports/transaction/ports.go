// Package transaction содержит общий договор фиксации для транзакционных портов.
package transaction

// CommitObserver регистрирует наблюдение, которое выполнится только после фиксации.
type CommitObserver interface {
	// AfterCommit откладывает наблюдение до успешной фиксации данных.
	AfterCommit(func())
}

// CommitHooks хранит отложенные наблюдения в порядке регистрации.
type CommitHooks struct {
	callbacks []func()
}

// AfterCommit добавляет наблюдение к текущей транзакции.
func (h *CommitHooks) AfterCommit(fn func()) {
	h.callbacks = append(h.callbacks, fn)
}

// Notify выполняет наблюдения после успешной фиксации в порядке регистрации.
func (h *CommitHooks) Notify() {
	for _, observe := range h.callbacks {
		observe()
	}
}
