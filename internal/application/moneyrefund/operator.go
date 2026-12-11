package moneyrefund

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Page содержит ограниченный результат чтения исключений оператором.
type Page struct {
	Items      []ListItem `json:"items"`
	NextCursor string     `json:"nextCursor,omitempty"`
}

// ListItem показывает адрес и состояние одной операции в списке.
type ListItem struct {
	moneyrefund.ServiceView
	PurchaseID ids.UUID     `json:"purchaseId"`
	TenantID   ids.TenantID `json:"tenantId"`
	OrderID    string       `json:"orderId"`
	Kind       string       `json:"kind"`
	BasisID    string       `json:"basisId"`
	Delivery   string       `json:"projectionDeliveryState"`
}

// OperatorDetail содержит отобранные данные операции и страницу попыток.
type OperatorDetail struct {
	Currency string `json:"currency"`
	Mode     string `json:"mode,omitempty"`
	moneyrefund.Operation
	Share          moneyrefund.Share    `json:"share"`
	Payment        *moneyrefund.Payment `json:"payment,omitempty"`
	PaymentID      ids.UUID             `json:"paymentId,omitempty"`
	Confirmed      bool                 `json:"paymentConfirmed"`
	CanRetry       bool                 `json:"canRetry"`
	Attempts       []OperatorAttempt    `json:"attempts,omitempty"`
	AttemptsBefore int                  `json:"attemptsBefore,omitempty"`
}

// OperatorAttempt показывает диагностику без реквизитов запроса и ответа кассы.
type OperatorAttempt struct {
	moneyrefund.Attempt
	LastError string `json:"lastError,omitempty"`
}

// List читает страницу операций по курсору и фильтрам.
func (s *Service) List(ctx context.Context, state, tenant, after, limit string) (Page, error) {
	filter, err := parseRefundFilter(state, tenant, after, limit)
	if err != nil {
		return Page{}, err
	}
	items, err := s.reader.List(ctx, filter)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: make([]ListItem, 0, len(items))}
	if len(items) == filter.Limit {
		items = items[:len(items)-1]
		last := items[len(items)-1]
		key := last.UpdatedAt.UTC().Format(time.RFC3339Nano) + "/" + string(last.ID)
		page.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(key))
	}
	for _, o := range items {
		page.Items = append(page.Items, ListItem{
			ServiceView: o.ServiceView(),
			PurchaseID:  o.Fact.PurchaseID,
			TenantID:    o.Fact.TenantID,
			OrderID:     o.Fact.OrderID,
			Kind:        o.Fact.Kind,
			BasisID:     o.Fact.BasisID,
			Delivery:    o.Delivery,
		})
	}
	return page, nil
}

func parseRefundFilter(state, tenant, after, limit string) (ports.RefundFilter, error) {
	filter := ports.RefundFilter{State: state}
	switch state {
	case "", "all", moneyrefund.Pending, moneyrefund.Succeeded, moneyrefund.Failed, moneyrefund.NotRequired:
	default:
		return filter, moneyrefund.ErrQuery
	}
	var err error
	if tenant != "" {
		filter.Tenant, err = ids.ParseTenantID(tenant)
		if err != nil {
			return filter, moneyrefund.ErrQuery
		}
	}
	filter.Limit, err = pageLimit(limit, 25, 50)
	if err != nil {
		return filter, err
	}
	filter.Limit++
	if after == "" {
		return filter, nil
	}
	filter.Before, filter.ID, err = refundCursor(after)
	return filter, err
}

func refundCursor(after string) (time.Time, ids.UUID, error) {
	if len(after) > 120 {
		return time.Time{}, "", moneyrefund.ErrQuery
	}
	value, err := base64.RawURLEncoding.DecodeString(after)
	date, rawID, found := strings.Cut(string(value), "/")
	at, dateErr := time.Parse(time.RFC3339Nano, date)
	id, idErr := ids.ParseUUID(rawID)
	if err != nil || !found || dateErr != nil || idErr != nil {
		return time.Time{}, "", moneyrefund.ErrQuery
	}
	return at, id, nil
}

func pageLimit(raw string, fallback, maximum int) (int, error) {
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > maximum {
		return 0, moneyrefund.ErrQuery
	}
	return n, nil
}

// Detail возвращает адресную карточку и ограниченную историю попыток.
func (s *Service) Detail(ctx context.Context, id ids.UUID, before, rawLimit string) (OperatorDetail, error) {
	cursor, err := pageLimit(before, 0, 2147483647)
	if err != nil {
		return OperatorDetail{}, err
	}
	limit, err := pageLimit(rawLimit, 20, 20)
	if err != nil {
		return OperatorDetail{}, err
	}
	work, err := s.reader.Detail(ctx, id)
	if err != nil {
		return OperatorDetail{}, err
	}
	detail := OperatorDetail{
		Operation: work.Operation,
		Currency:  moneyrefund.RUB,
		Share:     work.Share,
		Confirmed: work.Share.Confirmed,
		Payment:   work.Share.Payment,
		CanRetry:  work.Operation.CanRetry(work.Share),
	}
	if detail.Payment != nil {
		detail.PaymentID = detail.Fact.PurchaseID
		detail.Mode = moneyrefund.Test
	}
	if work.Operation.Attempt == 0 {
		return detail, nil
	}
	attempts, err := s.reader.Attempts(ctx, id, cursor, limit+1)
	if err != nil {
		return detail, err
	}
	if len(attempts) > limit {
		attempts = attempts[:limit]
		detail.AttemptsBefore = attempts[limit-1].Number
	}
	detail.Attempts = make([]OperatorAttempt, len(attempts))
	for i, attempt := range attempts {
		detail.Attempts[i] = OperatorAttempt{Attempt: attempt, LastError: attempt.Result.LastError}
	}
	return detail, nil
}

// Retry ставит повтор подтверждённого отказа с аудитом и проверкой версии.
func (s *Service) Retry(ctx context.Context, command ports.RefundCommand) (ports.RefundCommand, error) {
	var result ports.RefundCommand
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		store := tx.MoneyRefunds()
		previous, err := store.RetryCommand(ctx, command.ID)
		if err != nil {
			return err
		}
		if previous.ID != "" {
			result, err = matchRetry(command, previous)
			return err
		}
		result, err = s.retryNew(ctx, tx, command)
		return err
	})
	if errors.Is(err, moneyrefund.ErrConflict) {
		return s.retryRace(ctx, command)
	}
	return result, err
}

func (s *Service) retryNew(
	ctx context.Context, tx ports.Tx, command ports.RefundCommand,
) (ports.RefundCommand, error) {
	store := tx.MoneyRefunds()
	work, err := store.ForOperation(ctx, command.RefundID)
	if err != nil {
		return command, err
	}
	before := work.Operation
	if before.Version != command.ExpectedVersion {
		return command, moneyrefund.ErrConflict
	}
	o := before
	if err := moneyrefund.NewTransition(&work.Share, &o).Retry(); err != nil {
		return command, err
	}
	command.At = s.clock.Now().UTC().Truncate(time.Microsecond)
	command.AcceptedVersion = o.Version + 1
	if err := store.SaveRetry(ctx, command); err != nil {
		return command, err
	}
	return command, saveTransition(ctx, tx, work.Share, before, o, command.At)
}

func (s *Service) retryRace(ctx context.Context, command ports.RefundCommand) (ports.RefundCommand, error) {
	var result ports.RefundCommand
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		previous, err := tx.MoneyRefunds().RetryCommand(ctx, command.ID)
		if err != nil {
			return err
		}
		result, err = matchRetry(command, previous)
		return err
	})
	return result, err
}

func matchRetry(command, previous ports.RefundCommand) (ports.RefundCommand, error) {
	if previous.ID != command.ID || previous.RefundID != command.RefundID ||
		previous.Actor != command.Actor || previous.ExpectedVersion != command.ExpectedVersion {
		return ports.RefundCommand{}, moneyrefund.ErrConflict
	}
	return previous, nil
}
