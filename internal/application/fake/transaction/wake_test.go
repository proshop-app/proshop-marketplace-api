package transaction_test

import (
	"sync"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake/transaction"
	porttx "github.com/proshop-app/proshop-marketplace/internal/application/ports/transaction"
)

// TestWakeSeesCommittedState проверяет доступ наблюдения к опубликованному снимку.
func TestWakeSeesCommittedState(t *testing.T) {
	var lock sync.Mutex
	value := 1
	woke := false
	err := transaction.Run(&lock, func() (*porttx.CommitHooks, error) {
		var hooks porttx.CommitHooks
		value = 2
		hooks.AfterCommit(func() {
			if !lock.TryLock() {
				t.Error("наблюдение вызвано под блокировкой снимка")
				return
			}
			defer lock.Unlock()
			woke = value == 2
		})
		return &hooks, nil
	})
	if err != nil || !woke {
		t.Fatalf("наблюдение не увидело фиксацию: woke=%t, err=%v", woke, err)
	}
}
