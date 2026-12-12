package moneyrefund

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/application/taskexecutor"
)

const (
	executionSlots  = 8
	projectionSlots = 4
	refundLease     = 30 * time.Second
	refundTimeout   = 12 * time.Second
)

// NewWorker даёт выплатам и проекциям отдельные полосы с одним местом на магазин в каждой.
func NewWorker(queue ports.TaskQueue, clock ports.Clock, service *Service, maxAttempts int) *taskexecutor.Executor {
	config := taskexecutor.Config{
		Database:        ports.DatabaseBackground,
		MaxAttempts:     maxAttempts,
		Lease:           refundLease,
		HandlingTimeout: refundTimeout,
		StoreTimeout:    providerTimeout,
	}
	lanes := []taskexecutor.Lane{
		{Kind: TaskExecute, Workers: executionSlots, PerTenant: 1, Handle: taskexecutor.Handle(service.Execute)},
		{Kind: TaskProjection, Workers: projectionSlots, PerTenant: 1, Handle: service.Project},
	}
	return taskexecutor.New(queue, clock, config, lanes)
}
