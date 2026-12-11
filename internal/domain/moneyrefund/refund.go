// Package moneyrefund описывает денежные обязательства и оплаченные доли продавцов.
package moneyrefund

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// Виды оснований, режим кассы, состояния и причины денежного возврата.
const (
	Receipt   = "receipt"
	Unclaimed = "unclaimed"
	Test      = "test"
	RUB       = "RUB"

	Pending     = "pending"
	Succeeded   = "succeeded"
	Failed      = "failed"
	NotRequired = "not_required"

	CheckingPayment = "checking_payment"
	Queued          = "queued"
	Sending         = "sending"
	Processing      = "provider_processing"
	Reconciling     = "reconciling"

	PaymentUnavailable = "PAYMENT_UNAVAILABLE"
	PaymentUnconfirmed = "PAYMENT_UNCONFIRMED"
	BasisConflict      = "BASIS_CONFLICT"
	ProviderDeclined   = "PROVIDER_DECLINED"
	ReviewRequired     = "REVIEW_REQUIRED"
)

// Ошибки денежного сценария и операторских запросов.
var (
	ErrBasis    = errs.New(errs.Invalid, "money_refund.invalid_basis", "Некорректное основание возврата денег.")
	ErrConflict = errs.New(errs.Conflict, "money_refund.conflict", "Возврат изменился или повтор недоступен.")
	ErrNotFound = errs.New(errs.NotFound, "money_refund.not_found", "Возврат денег не найден.")
	ErrQuery    = errs.New(errs.Invalid, "money_refund.invalid_query", "Некорректные параметры возврата денег.")
)

// Address однозначно связывает покупку с заказом продавца.
type Address struct {
	PurchaseID         ids.UUID     `json:"purchaseId"`
	TenantID           ids.TenantID `json:"tenantId"`
	GroupID            string       `json:"groupId"`
	OrderID            string       `json:"orderId"`
	ExternalCheckoutID string       `json:"externalCheckoutId"`
}

// Fact хранит неизменяемое основание и автора подтверждения невыкупа.
type Fact struct {
	Address
	Kind               string     `json:"kind"`
	BasisID            string     `json:"basisId"`
	At                 time.Time  `json:"at"`
	Items              []Accepted `json:"items,omitempty"`
	ConfirmedBy        string     `json:"confirmedBy,omitempty"`
	ConfirmedAt        *time.Time `json:"confirmedAt,omitempty"`
	OutboundShipmentID string     `json:"outboundShipmentId,omitempty"`
	Carrier            string     `json:"carrier,omitempty"`
}

// Accepted содержит запрошенное и фактически принятое количество одной позиции.
type Accepted struct {
	ItemID   ids.ProductID `json:"itemId"`
	Quantity int           `json:"quantity"`
	Accepted int           `json:"acceptedQuantity"`
}

// PaidLine закрепляет оплачённую сумму за всеми единицами позиции.
type PaidLine struct {
	ItemID   ids.ProductID `json:"itemId"`
	Quantity int           `json:"quantity"`
	Paid     money.Money   `json:"paidLineMinor"`
}

// Payment хранит исходный снимок оплаты доли и доставки покупателя.
type Payment struct {
	Address
	Amount   money.Money `json:"amountMinor"`
	Outbound money.Money `json:"outboundMinor"`
	Lines    []PaidLine  `json:"lines"`
}

// Share учитывает закреплённые единицы, обязательства и активные резервы.
type Share struct {
	Payment   *Payment              `json:"-"`
	Confirmed bool                  `json:"-"`
	Version   int64                 `json:"-"`
	Blocked   bool                  `json:"blocked"`
	Kind      string                `json:"kind,omitempty"`
	Accepted  map[ids.ProductID]int `json:"accepted,omitempty"`
	Assigned  money.Money           `json:"assignedMinor"`
	Reserved  money.Money           `json:"reservedMinor"`
	Succeeded money.Money           `json:"succeededMinor"`
	Summary   Summary               `json:"summary"`
}

// Range закрепляет полуоткрытый диапазон оплаченных единиц и его сумму.
type Range struct {
	ItemID ids.ProductID `json:"itemId"`
	Start  int           `json:"start"`
	End    int           `json:"end"`
	Amount money.Money   `json:"amountMinor"`
}

// Calculation фиксирует результат расчёта для всех попыток операции.
type Calculation struct {
	Version  int         `json:"version"`
	Goods    money.Money `json:"goodsMinor"`
	Outbound money.Money `json:"outboundMinor"`
	Amount   money.Money `json:"amountMinor"`
	Ranges   []Range     `json:"ranges,omitempty"`
}

// Source связывает обязательство с доставленным событием и ревизией снимка.
type Source struct {
	EventID  string `json:"eventId"`
	Revision int64  `json:"revision,omitempty"`
}

// Operation представляет обязательство по одному денежному основанию.
type Operation struct {
	originState   string
	Source        Source       `json:"source"`
	ID            ids.UUID     `json:"id"`
	Fact          Fact         `json:"fact"`
	Digest        string       `json:"-"`
	State         string       `json:"state"`
	Stage         string       `json:"stage,omitempty"`
	Failure       string       `json:"failureCode,omitempty"`
	Version       int64        `json:"version"`
	CreatedAt     time.Time    `json:"createdAt"`
	UpdatedAt     time.Time    `json:"updatedAt"`
	NextCheckAt   *time.Time   `json:"nextCheckAt,omitempty"`
	SucceededAt   *time.Time   `json:"succeededAt,omitempty"`
	Calculation   *Calculation `json:"calculation,omitempty"`
	Attempt       int          `json:"attemptNo"`
	ReceiptStatus string       `json:"receiptStatus,omitempty"`
	Delivery      string       `json:"projectionDeliveryState,omitempty"`
	DeliveryError string       `json:"projectionDeliveryError,omitempty"`
}

// Public показывает покупателю состояние выплаты без реквизитов кассы.
type Public struct {
	ID          ids.UUID     `json:"id"`
	State       string       `json:"state"`
	Currency    string       `json:"currency"`
	Mode        string       `json:"mode,omitempty"`
	UpdatedAt   time.Time    `json:"updatedAt"`
	Amount      *money.Money `json:"amountMinor,omitempty"`
	SucceededAt *time.Time   `json:"succeededAt,omitempty"`
	Reason      string       `json:"reasonCode,omitempty"`
}

// Detail дополняет покупательский ответ суммами товаров и доставки.
type Detail struct {
	Public
	Goods    *money.Money `json:"goodsMinor,omitempty"`
	Outbound *money.Money `json:"outboundMinor,omitempty"`
}

// Summary даёт итог по всем обязательствам одной группы.
type Summary struct {
	Currency            string      `json:"currency"`
	Mode                string      `json:"mode,omitempty"`
	PendingCount        int         `json:"pendingCount"`
	PendingKnown        money.Money `json:"pendingKnownMinor"`
	PendingUnknownCount int         `json:"pendingUnknownCount"`
	Succeeded           money.Money `json:"succeededMinor"`
	FailedCount         int         `json:"failedCount"`
	FailedKnown         money.Money `json:"failedKnownMinor"`
	FailedUnknownCount  int         `json:"failedUnknownCount"`
	NotRequiredCount    int         `json:"notRequiredCount"`
	UpdatedAt           time.Time   `json:"updatedAt"`
}

// NewOperation создаёт обязательство до подтверждения и резерва суммы.
func NewOperation(id ids.UUID, fact Fact, source Source, digest string, now time.Time) Operation {
	return Operation{
		ID:        id,
		Source:    source,
		Fact:      fact,
		Digest:    digest,
		State:     Pending,
		Stage:     CheckingPayment,
		CreatedAt: now,
		UpdatedAt: now,
	}
}

// Public строит доступное покупателю представление операции.
func (o Operation) Public() Detail {
	result := Detail{Public: Public{
		ID:          o.ID,
		State:       o.State,
		Currency:    RUB,
		UpdatedAt:   o.UpdatedAt,
		SucceededAt: o.SucceededAt,
	}}
	if o.Calculation != nil {
		result.Mode = Test
		result.Amount = &o.Calculation.Amount
		result.Goods = &o.Calculation.Goods
		result.Outbound = &o.Calculation.Outbound
	}
	switch {
	case o.Failure == PaymentUnavailable:
		result.Reason = PaymentUnavailable
	case o.State == Failed:
		result.Reason = ProviderDeclined
	case o.Stage == Reconciling:
		result.Reason = ReviewRequired
	}
	return result
}

// MarkSaved запоминает состояние, из которого разрешено условное обновление.
func (o *Operation) MarkSaved() {
	o.originState = o.State
}

// OriginState возвращает состояние прочитанной версии.
func (o Operation) OriginState() string {
	return o.originState
}

func (o *Operation) deferWork(stage, reason string, until *time.Time) bool {
	if o.Stage == stage && o.Failure == reason && sameDeadline(o.NextCheckAt, until) {
		return false
	}
	o.Stage, o.Failure, o.NextCheckAt = stage, reason, until
	return true
}

func sameDeadline(left, right *time.Time) bool {
	if left == nil || right == nil {
		return left == right
	}
	return left.Equal(*right)
}

func (o *Operation) advance(now time.Time) {
	o.Version++
	o.UpdatedAt = now
	o.Delivery = Pending
	o.DeliveryError = ""
}

// CanRetry разрешает повтор только для окончательно отклонённого обязательства.
func (o Operation) CanRetry(share Share) bool {
	return o.State == Failed && !share.Blocked
}
