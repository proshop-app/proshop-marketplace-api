package core

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

// TestNativeSQLState проверяет класс, ключ и сохранение причины ошибки PostgreSQL.
func TestNativeSQLState(t *testing.T) {
	states := map[string]*errs.Error{
		"08006": ErrUnavailable,
		"53300": ErrUnavailable,
		"57P01": ErrUnavailable,
		"23503": errSQLConstraint,
		"23505": errSQLConstraint,
		"23P01": errSQLConstraint,
		"40001": errSQLContention,
		"40P01": errSQLContention,
		"57014": errSQLFailure,
		"42P01": errSQLFailure,
	}
	for state, want := range states {
		t.Run(state, func(t *testing.T) {
			cause := &pgconn.PgError{Code: state}
			err := nativeFailure(fmt.Errorf("запрос: %w", cause), nil)
			var pgError *pgconn.PgError
			if !errors.Is(err, want) || errs.CodeOf(err) != want.Code() {
				t.Fatalf("классификация SQLSTATE %s: %v", state, err)
			}
			if !errors.As(err, &pgError) || pgError != cause {
				t.Fatalf("SQLSTATE %s: %v", state, err)
			}
		})
	}
}

// TestNativeErrorPrecedence проверяет отмену, отсутствие строк и ошибки со своим классом.
func TestNativeErrorPrecedence(t *testing.T) {
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded, pgx.ErrNoRows, errSQLConstraint} {
		err := fmt.Errorf("запрос: %w", cause)
		if got := nativeFailure(err, nil); !errors.Is(got, err) || errs.CodeOf(got) != errs.CodeOf(err) {
			t.Errorf("закрытое соединение подменило ошибку %v: %v", err, got)
		}
	}
	cause := errors.New("связь потеряна")
	if err := nativeFailure(cause, nil); !errors.Is(err, ErrUnavailable) || !errors.Is(err, cause) {
		t.Fatalf("потеря соединения: %v", err)
	}
}
