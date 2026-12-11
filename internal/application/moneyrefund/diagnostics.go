package moneyrefund

import (
	"context"
	"errors"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

func cashOutcome(attempt moneyrefund.Attempt, result moneyrefund.CashResult, err error) string {
	switch {
	case errors.Is(err, moneyrefund.ErrConflict):
		return ports.RefundCallConflict
	case err != nil || result.State == moneyrefund.Unknown:
		return ports.RefundCallUnknown
	case !attempt.Accepts(result):
		return ports.RefundCallConflict
	case result.State == moneyrefund.Succeeded:
		return ports.RefundCallSucceeded
	case result.State == moneyrefund.Failed:
		return ports.RefundCallFailed
	default:
		return ports.RefundCallUnknown
	}
}

func callErrorClass(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return string(errs.CodeOf(err))
	}
}

func callErrorText(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded.Error()
	case errors.Is(err, context.Canceled):
		return context.Canceled.Error()
	}
	if typed, ok := errs.As(err); ok {
		return typed.Key() + ": " + typed.Message()
	}
	return err.Error()
}
