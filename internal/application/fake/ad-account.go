package fake

import (
	"context"
	"sync"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// AdHoldState — заморозка лицевого счёта в памяти.
type AdHoldState struct {
	ports.AdHold
	Captured bool
	Released bool
	Refunded money.Money
}

// AdAccount — лицевой счёт в памяти; повтор команды денег второй раз не двигает.
type AdAccount struct {
	mu sync.Mutex
	// Failure отвечает на любую команду вместо счёта.
	Failure   error
	available int64
	holds     map[ids.UUID]*AdHoldState
}

// NewAdAccount открывает счёт с деньгами в копейках.
func NewAdAccount(available int64) *AdAccount {
	return &AdAccount{available: available, holds: map[ids.UUID]*AdHoldState{}}
}

// Available — сколько можно потратить.
func (a *AdAccount) Available() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.available
}

// HoldState возвращает заморозку по ссылке.
func (a *AdAccount) HoldState(reference ids.UUID) AdHoldState {
	a.mu.Lock()
	defer a.mu.Unlock()
	if hold := a.holds[reference]; hold != nil {
		return *hold
	}
	return AdHoldState{}
}

// Hold замораживает деньги под заявку.
func (a *AdAccount) Hold(_ context.Context, hold ports.AdHold) error {
	return a.do(func() error {
		if a.holds[hold.Reference] != nil {
			return nil
		}
		if missing := hold.Amount.Kopecks() - a.available; missing > 0 {
			return &promotion.FundsError{Missing: money.FromKopecks(missing)}
		}
		a.available -= hold.Amount.Kopecks()
		a.holds[hold.Reference] = &AdHoldState{AdHold: hold}
		return nil
	})
}

// Capture списывает замороженное.
func (a *AdAccount) Capture(_ context.Context, reference ids.UUID) error {
	return a.do(func() error {
		if hold := a.holds[reference]; hold != nil {
			hold.Captured = true
		}
		return nil
	})
}

// Release снимает заморозку.
func (a *AdAccount) Release(_ context.Context, reference ids.UUID) error {
	return a.do(func() error {
		if hold := a.holds[reference]; hold != nil && !hold.Released {
			hold.Released = true
			a.available += hold.Amount.Kopecks()
		}
		return nil
	})
}

// Refund доводит возврат до итоговой суммы.
func (a *AdAccount) Refund(_ context.Context, reference ids.UUID, total money.Money) error {
	return a.do(func() error {
		if hold := a.holds[reference]; hold != nil {
			a.available += total.Kopecks() - hold.Refunded.Kopecks()
			hold.Refunded = total
		}
		return nil
	})
}

func (a *AdAccount) do(command func() error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.Failure != nil {
		return a.Failure
	}
	return command()
}
