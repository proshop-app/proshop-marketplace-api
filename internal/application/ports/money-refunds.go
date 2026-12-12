package ports

import (
	"context"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	// TaskExecuteMoneyRefund advances one refund in its tenant's execution lane.
	TaskExecuteMoneyRefund = "money-refund.execute"
	// TaskProjectMoneyRefund delivers an absolute projection to one seller.
	TaskProjectMoneyRefund = "money-refund.projection"
)

// Каналы и исходы вызовов для метрик денежных возвратов.
const (
	RefundCallCash       = "cash"
	RefundCallProjection = "projection"
	RefundCallSucceeded  = "succeeded"
	RefundCallFailed     = "failed"
	RefundCallUnknown    = "unknown"
	RefundCallConflict   = "conflict"
)

// RefundIntake фиксирует денежное основание в транзакции обработчика приёмки.
type RefundIntake interface {
	MarkFact(context.Context, Tx, string, moneyrefund.Fact) (string, error)
	Admit(context.Context, Tx, moneyrefund.Fact, moneyrefund.Source, string) error
}

// MoneyRefundStore выполняет адресные записи в транзакции UnitOfWork.
type MoneyRefundStore interface {
	Capture(context.Context, ids.UUID, []moneyrefund.Payment) error
	Confirm(context.Context, ids.UUID, map[ids.TenantID]string, time.Time) error
	MarkFact(context.Context, string, string, time.Time) (string, bool, error)
	MatchesOrder(context.Context, moneyrefund.Address) (bool, error)
	ForFact(context.Context, moneyrefund.Fact) (RefundWork, error)
	ForOperation(context.Context, ids.UUID) (RefundWork, error)
	SaveShare(context.Context, moneyrefund.Address, moneyrefund.Share) error
	SaveOperation(context.Context, moneyrefund.Operation) error
	SaveAttempt(context.Context, ids.UUID, moneyrefund.Attempt) error
	SaveDelivery(context.Context, RefundDelivery, TaskResolution) error
	RetryCommand(context.Context, ids.UUID) (RefundCommand, error)
	SaveRetry(context.Context, RefundCommand) error
}

// RefundWork содержит операцию, долю и текущую попытку для перехода.
type RefundWork struct {
	Share     moneyrefund.Share
	Operation moneyrefund.Operation
	Attempt   moneyrefund.Attempt
}

// RefundCommand связывает именного оператора и ключ команды с принятым результатом.
type RefundCommand struct {
	ID              ids.UUID  `json:"commandId"`
	RefundID        ids.UUID  `json:"refundId"`
	ExpectedVersion int64     `json:"expectedVersion"`
	Actor           string    `json:"-"`
	AcceptedVersion int64     `json:"version"`
	At              time.Time `json:"acceptedAt"`
}

// RefundFilter задаёт одну ограниченную страницу списка оператора.
type RefundFilter struct {
	State  string
	Tenant ids.TenantID
	Before time.Time
	ID     ids.UUID
	Limit  int
}

// RefundReader читает операторские страницы и готовую проекцию.
type RefundReader interface {
	List(context.Context, RefundFilter) ([]moneyrefund.Operation, error)
	Detail(context.Context, ids.UUID) (RefundWork, error)
	Attempts(context.Context, ids.UUID, int, int) ([]moneyrefund.Attempt, error)
	Projection(context.Context, ids.UUID) (RefundProjection, error)
}

// RefundProjection содержит готовую доставку на одну версию операции.
type RefundProjection struct {
	Address  moneyrefund.Address
	Value    moneyrefund.Projection
	Delivery string
}

// RefundDelivery содержит результат передачи продавцу для одной версии операции.
type RefundDelivery struct {
	RefundID ids.UUID
	Version  int64
	State    string
	Error    string
}

// RefundCall учитывает один внешний вызов и передаёт в журнал только класс ошибки.
type RefundCall struct {
	TenantID   ids.TenantID
	RefundID   ids.UUID
	Attempt    int
	Channel    string
	Outcome    string
	ErrorClass string
}

// RefundObserver получает диагностику внешнего вызова денежного сценария.
type RefundObserver interface {
	RecordRefundCall(context.Context, RefundCall)
}

// RefundCash выполняет адресные операции тестовой кассы.
// Сообщения адаптера доступны оператору и не должны содержать секреты или тело ответа.
type RefundCash interface {
	CreateShareRefund(context.Context, moneyrefund.CashRequest) (moneyrefund.CashResult, error)
	GetShareRefund(context.Context, moneyrefund.CashRequest, string) (moneyrefund.CashResult, error)
}

// SellerRefundProjection доставляет состояние денежного возврата магазину.
// Сообщения адаптера доступны оператору и не должны содержать секреты или тело ответа.
type SellerRefundProjection interface {
	PutMoneyRefundProjection(context.Context, moneyrefund.Address, moneyrefund.Projection) error
}
