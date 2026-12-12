package core

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

const (
	connectionException   = "08"
	insufficientResources = "53"
	foreignKeyViolation   = "23503"
	exclusionViolation    = "23P01"
	serializationFailure  = "40001"
	deadlockDetected      = "40P01"
	adminShutdown         = "57P01"
	crashShutdown         = "57P02"
	cannotConnectNow      = "57P03"
)

// sqlStateError — ошибка драйвера, сообщающая код PostgreSQL.
type sqlStateError interface {
	SQLState() string
}

func nativeFailure(err error, conn *pgx.Conn) error {
	switch {
	case err == nil, errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded),
		errors.Is(err, pgx.ErrNoRows):
		return err
	}
	if _, classified := errs.As(err); classified {
		return err
	}
	var sqlError sqlStateError
	if errors.As(err, &sqlError) {
		return classifySQLState(sqlError.SQLState()).Wrap(err)
	}
	if conn == nil || conn.IsClosed() {
		return ErrUnavailable.Wrap(err)
	}
	return errSQLFailure.Wrap(err)
}

func nativeTransactionFailure(err error, conn *pgx.Conn) error {
	if err == nil {
		return nil
	}

	failure := nativeFailure(err, conn)
	if conn.IsClosed() {
		return failure
	}
	if _, classified := errs.As(err); classified {
		return failure
	}
	switch errs.CodeOf(failure) {
	case errs.Conflict, errs.Unavailable:
		// Сохраняем публичный ответ для неожиданных SQLSTATE в смешанной транзакции.
		// Причина остаётся доступна через errors.As, поэтому репозиторий может распознать свой конфликт.
		return errSQLFailure.Wrap(failure)
	}
	return failure
}

func classifySQLState(state string) *errs.Error {
	switch state {
	case UniqueViolation, foreignKeyViolation, exclusionViolation:
		return errSQLConstraint
	case serializationFailure, deadlockDetected:
		return errSQLContention
	case adminShutdown, crashShutdown, cannotConnectNow:
		return ErrUnavailable
	}
	if strings.HasPrefix(state, connectionException) || strings.HasPrefix(state, insufficientResources) {
		return ErrUnavailable
	}
	return errSQLFailure
}
