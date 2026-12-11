package moneyrefund

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// Unknown означает, что касса могла принять попытку.
const Unknown = "unknown"

// CashRequest фиксирует адрес доли, попытку и неизменяемое тело отправки.
type CashRequest struct {
	Address
	RefundID    ids.UUID    `json:"refundId"`
	AttemptKey  string      `json:"attemptKey"`
	Account     string      `json:"accountScope"`
	Currency    string      `json:"currency"`
	Calculation Calculation `json:"calculation"`
	ShareAmount money.Money `json:"shareAmountMinor"`
}

// CashResult возвращает реквизиты и подтверждённый кассой исход.
type CashResult struct {
	Address
	RefundID      ids.UUID    `json:"refundId"`
	AttemptKey    string      `json:"attemptKey"`
	Account       string      `json:"accountScope"`
	Currency      string      `json:"currency"`
	Amount        money.Money `json:"amountMinor"`
	ID            string      `json:"providerRefundId,omitempty"`
	State         string      `json:"state"`
	At            time.Time   `json:"at"`
	ReceiptStatus string      `json:"receiptStatus,omitempty"`
	LastError     string      `json:"lastError,omitempty"`
}

// Attempt хранит неизменяемый запрос, последний результат и сроки проверки.
type Attempt struct {
	Number     int         `json:"attemptNo"`
	Key        string      `json:"-"`
	Digest     string      `json:"requestDigest"`
	Request    CashRequest `json:"-"`
	Result     CashResult  `json:"-"`
	ProviderID string      `json:"providerRefundId,omitempty"`
	State      string      `json:"state"`
	StartedAt  time.Time   `json:"startedAt"`
	CheckedAt  *time.Time  `json:"checkedAt,omitempty"`
}

// Projection содержит абсолютную сводку группы и одну операцию для магазина.
type Projection struct {
	ExternalCheckoutID string             `json:"externalCheckoutId"`
	GroupID            string             `json:"groupId"`
	PaymentID          ids.UUID           `json:"paymentId,omitempty"`
	GroupVersion       int64              `json:"groupVersion"`
	Summary            Summary            `json:"summary"`
	Refund             ProjectedOperation `json:"refund"`
}

// ProjectedOperation связывает доставляемую проекцию с заявкой или заказом.
type ProjectedOperation struct {
	Kind        string      `json:"kind"`
	BasisID     string      `json:"basisId"`
	MoneyRefund ServiceView `json:"moneyRefund"`
}

// ServiceView добавляет версию и служебную диагностику к суммам выплаты.
type ServiceView struct {
	Detail
	Stage         string `json:"stage,omitempty"`
	Version       int64  `json:"version"`
	Failure       string `json:"failureCode,omitempty"`
	ReceiptStatus string `json:"receiptStatus,omitempty"`
}

// ServiceView добавляет к суммам версию и диагностику для оператора.
func (o Operation) ServiceView() ServiceView {
	return ServiceView{
		Detail:        o.Public(),
		Stage:         o.Stage,
		Version:       o.Version,
		Failure:       o.Failure,
		ReceiptStatus: o.ReceiptStatus,
	}
}

// Matches сверяет полученные реквизиты с сохранённым запросом.
func (r CashResult) Matches(request CashRequest) bool {
	return r.Address == request.Address && r.RefundID == request.RefundID &&
		r.AttemptKey == request.AttemptKey && r.Account == request.Account &&
		r.Currency == request.Currency && r.Amount == request.Calculation.Amount &&
		r.ID != "" && !r.At.IsZero()
}

// Accepts проверяет, что ответ принадлежит этой попытке и уже известному возврату кассы.
func (a Attempt) Accepts(result CashResult) bool {
	return result.Matches(a.Request) && (a.ProviderID == "" || result.ID == a.ProviderID)
}

// Record сохраняет ответ и последнюю ошибку вызова, в том числе после успешной сверки.
func (a *Attempt) Record(result CashResult, now time.Time) bool {
	matches := result.State != Unknown && a.Accepts(result)
	if matches {
		a.ProviderID = result.ID
	}
	if result.LastError == "" {
		result.LastError = a.Result.LastError
	}
	a.Result, a.State, a.CheckedAt = result, result.State, &now
	return matches
}
