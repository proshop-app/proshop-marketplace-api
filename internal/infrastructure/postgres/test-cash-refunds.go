package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

const (
	lockTestCashShare   = `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`
	readTestCashAttempt = `SELECT request, result FROM test_cash_refunds WHERE attempt_key = $1`
	readTestCashID      = `SELECT request, result FROM test_cash_refunds WHERE provider_id = $1`
	saveTestCashAttempt = `
		INSERT INTO test_cash_refunds (attempt_key, provider_id, purchase_id, tenant_id, request, result)
		VALUES ($1,$2,$3,$4,$5,$6)`
	chargeTestCashShare = `
		INSERT INTO test_cash_refund_shares (purchase_id, tenant_id, amount, spent) VALUES ($1,$2,$3,$4)
		ON CONFLICT (purchase_id, tenant_id) DO UPDATE
		SET spent = test_cash_refund_shares.spent + EXCLUDED.spent
		WHERE test_cash_refund_shares.amount = EXCLUDED.amount
		  AND test_cash_refund_shares.spent <= test_cash_refund_shares.amount - EXCLUDED.spent`
)

var errTestCashStore = errs.New(errs.Internal, "money_refund.test_cash_store", "Ошибка хранилища тестовой кассы.")

// TestRefundCash сохраняет результат симуляции до ответа исполнителю.
type TestRefundCash struct {
	pool  *core.ClassPool
	clock ports.Clock
}

// NewTestRefundCash связывает журнал симулятора с фоновым пулом.
func NewTestRefundCash(pool *core.ClassPool, clock ports.Clock) *TestRefundCash {
	return &TestRefundCash{pool: pool, clock: clock}
}

// CreateShareRefund атомарно записывает единственный тестовый результат на ключ попытки.
func (c *TestRefundCash) CreateShareRefund(
	ctx context.Context, request moneyrefund.CashRequest,
) (result moneyrefund.CashResult, err error) {
	if request.Currency != moneyrefund.RUB || request.Account != moneyrefund.Test ||
		request.Calculation.Amount.IsZero() || request.Calculation.Amount.IsNegative() ||
		request.Calculation.Amount.Cmp(request.ShareAmount) > 0 {
		return result, moneyrefund.ErrConflict
	}
	err = pgx.BeginFunc(ctx, c.pool.Native(), func(tx pgx.Tx) error {
		var err error
		result, err = c.record(ctx, tx, request)
		return err
	})
	return result, safeTestCashError(err)
}

func (c *TestRefundCash) record(
	ctx context.Context, tx pgx.Tx, request moneyrefund.CashRequest,
) (moneyrefund.CashResult, error) {
	scope := "test-refund:" + string(request.PurchaseID) + ":" + string(request.TenantID)
	if _, err := tx.Exec(ctx, lockTestCashShare, scope); err != nil {
		return moneyrefund.CashResult{}, err
	}
	old, err := readTestCash(tx.QueryRow(ctx, readTestCashAttempt, request.AttemptKey), request)
	if !errors.Is(err, pgx.ErrNoRows) {
		return old, err
	}
	result := moneyrefund.CashResult{
		Address:       request.Address,
		RefundID:      request.RefundID,
		AttemptKey:    request.AttemptKey,
		Account:       request.Account,
		Currency:      request.Currency,
		Amount:        request.Calculation.Amount,
		ID:            "test:" + request.AttemptKey,
		State:         moneyrefund.Succeeded,
		At:            c.clock.Now().UTC(),
		ReceiptStatus: moneyrefund.Succeeded,
	}
	if err := c.applyAmount(ctx, tx, request, &result); err != nil {
		return moneyrefund.CashResult{}, err
	}
	return result, persistTestCash(ctx, tx, request, result)
}

func (c *TestRefundCash) applyAmount(
	ctx context.Context, tx pgx.Tx, request moneyrefund.CashRequest, result *moneyrefund.CashResult,
) error {
	tag, err := tx.Exec(
		ctx,
		chargeTestCashShare,
		request.PurchaseID,
		request.TenantID,
		request.ShareAmount.Kopecks(),
		request.Calculation.Amount.Kopecks(),
	)
	if err == nil && tag.RowsAffected() == 0 {
		result.State, result.ReceiptStatus = moneyrefund.Failed, ""
	}
	return err
}

func persistTestCash(
	ctx context.Context, tx pgx.Tx, request moneyrefund.CashRequest, result moneyrefund.CashResult,
) error {
	original, err := json.Marshal(request)
	if err != nil {
		return err
	}
	final, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = tx.Exec(
		ctx,
		saveTestCashAttempt,
		request.AttemptKey,
		result.ID,
		request.PurchaseID,
		request.TenantID,
		string(original),
		string(final),
	)
	return err
}

// GetShareRefund читает сохранённый итог по ID тестовой кассы.
func (c *TestRefundCash) GetShareRefund(
	ctx context.Context, request moneyrefund.CashRequest, providerID string,
) (moneyrefund.CashResult, error) {
	result, err := readTestCash(c.pool.Native().QueryRow(ctx, readTestCashID, providerID), request)
	return result, safeTestCashError(err)
}

func readTestCash(row returnScanner, request moneyrefund.CashRequest) (moneyrefund.CashResult, error) {
	var result moneyrefund.CashResult
	var original, raw []byte
	if err := row.Scan(&original, &raw); err != nil {
		return result, err
	}
	var recorded moneyrefund.CashRequest
	if err := json.Unmarshal(original, &recorded); err != nil {
		return result, err
	}
	expected, err := json.Marshal(request)
	if err != nil {
		return result, err
	}
	previous, err := json.Marshal(recorded)
	if err != nil {
		return result, err
	}
	if string(previous) != string(expected) {
		return result, moneyrefund.ErrConflict
	}
	err = json.Unmarshal(raw, &result)
	return result, err
}

// Сообщение оператора получает класс отказа PostgreSQL без текста запросов, параметров и реквизитов пула.
func safeTestCashError(err error) error {
	switch {
	case err == nil, errors.Is(err, moneyrefund.ErrConflict):
		return err
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, pgx.ErrNoRows):
		return errTestCashStore.WithMessage("В тестовой кассе отсутствует запись возврата.").Wrap(err)
	}

	var database *pgconn.PgError
	if errors.As(err, &database) {
		return errTestCashStore.WithMessage("PostgreSQL вернул SQLSTATE " + database.Code).Wrap(err)
	}
	return errTestCashStore.WithMessage(fmt.Sprintf("Ошибка тестовой кассы (%T).", err)).Wrap(err)
}
