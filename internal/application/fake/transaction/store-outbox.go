package transaction

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// OutboxRow — задача outbox в памяти.
type OutboxRow struct {
	// UnknownFailures считает временные отказы без известной причины.
	UnknownFailures int
	// FailedAt хранит время помещения в карантин.
	FailedAt *time.Time
	// FailureReason описывает причину помещения в карантин.
	FailureReason string
	// ID идентифицирует задачу.
	ID int64
	// Kind задаёт вид задачи.
	Kind string
	// TenantID идентифицирует магазин.
	TenantID ids.TenantID
	// DedupKey связывает повторные постановки одной задачи.
	DedupKey string
	// Payload содержит исходное тело задачи.
	Payload []byte
	// Attempts считает аренды и служит токеном владельца.
	Attempts int
	// NextAt задаёт следующий срок доступности.
	NextAt time.Time
	// DoneAt хранит время успешного завершения.
	DoneAt *time.Time
	// LastError содержит последнюю ошибку обработки.
	LastError string
	// CreatedAt хранит время постановки задачи.
	CreatedAt time.Time
}

// Claim арендует готовые задачи снимка и возвращает продолжение обхода полос.
func Claim(rows []OutboxRow, request ports.ClaimRequest) ports.ClaimResult {
	walk := claimWalk{request: request, rows: rows}
	kinds := walk.kinds()
	if len(kinds) == 0 {
		return ports.ClaimResult{Next: request.After}
	}
	for _, kind := range kinds {
		walk.visit(kind)
	}
	tasks := walk.take()
	taken := make(map[int64]int, len(tasks))
	for n := range tasks {
		taken[tasks[n].ID] = n
	}
	for n := range rows {
		if len(taken) == 0 {
			break
		}
		row := &rows[n]
		index, claimed := taken[row.ID]
		if claimed {
			row.Attempts++
			row.NextAt = request.LeaseUntil
			tasks[index].Attempts = row.Attempts
			delete(taken, row.ID)
		}
	}
	return ports.ClaimResult{
		Tasks: tasks,
		Next:  walk.next(),
	}
}
