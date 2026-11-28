package jobs

import (
	"context"
	"errors"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

type leaseRun func(context.Context, func(context.Context) error) error

func optionalLease(schedule ports.IntervalWork) leaseRun {
	if schedule == nil {
		return nil
	}
	return schedule.Run
}

// runUnderLease отделяет занятый интервал от отказа, оставляя реакцию за вызывающим циклом.
func runUnderLease(
	ctx context.Context,
	run leaseRun,
	pass func(context.Context) error,
	onBusy func(),
	onFailure func(error),
) bool {
	var err error
	if run == nil {
		err = pass(ctx)
	} else {
		err = run(ctx, pass)
	}
	switch {
	case err == nil:
		return true
	case errors.Is(err, ports.ErrIntervalTaken):
		if onBusy != nil {
			onBusy()
		}
	default:
		onFailure(err)
	}
	return false
}
