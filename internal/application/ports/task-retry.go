package ports

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

// MaxTaskBackoff — наибольшая пауза перед повтором задачи.
const MaxTaskBackoff = 10 * time.Minute

// TaskBackoff — пауза перед повтором: 1, 2, 4… секунд, не больше MaxTaskBackoff.
func TaskBackoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	if attempts > 16 {
		return MaxTaskBackoff
	}

	delay := time.Second << (attempts - 1)
	if delay > MaxTaskBackoff {
		return MaxTaskBackoff
	}

	return delay
}

// taskFailureReason отделяет постоянный отказ и исчерпание попыток от повторяемого сбоя.
func taskFailureReason(err error, unknownFailures, maxAttempts int) string {
	if err == nil || errs.RetryKindOf(err) == errs.RetryTransient {
		return ""
	}
	if errs.RetryKindOf(err) == errs.RetryPermanent {
		typed, _ := errs.As(err)
		return typed.Key()
	}
	if unknownFailures >= maxAttempts {
		return "attempts_exhausted"
	}
	return ""
}

// ResolveTask считает неизвестные сбои отдельно от токена аренды и сетевых повторов.
func ResolveTask(task Task, err error, at time.Time, maxAttempts int) TaskResolution {
	result := TaskResolution{
		ID:              task.ID,
		Attempts:        task.Attempts,
		UnknownFailures: task.UnknownFailures,
		At:              at,
	}
	if err == nil {
		return result
	}
	if errs.RetryKindOf(err) == errs.RetryUnknown {
		result.UnknownFailures++
	}
	result.Error = err.Error()
	result.FailureReason = taskFailureReason(err, result.UnknownFailures, maxAttempts)
	if result.FailureReason == "" {
		next := at.Add(TaskBackoff(task.Attempts))
		result.NextAt = &next
	}
	return result
}
