package core

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// UniqueViolation — SQLSTATE нарушения ограничения уникальности.
const UniqueViolation = "23505"

const codeForeignKeyViolation = "23503"

// IsUnique проверяет SQLSTATE уникальности и, если задано, имя ограничения.
func IsUnique(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != UniqueViolation {
		return false
	}

	return constraint == "" || pgErr.ConstraintName == constraint
}

// IsForeignKey проверяет SQLSTATE нарушения внешнего ключа.
func IsForeignKey(err error) bool {
	var pgErr *pgconn.PgError

	return errors.As(err, &pgErr) && pgErr.Code == codeForeignKeyViolation
}

// NotFound проверяет отсутствие строки в результате запроса.
func NotFound(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}

// JSONArg передаёт сырой JSON как параметр jsonb, а пустой срез как NULL.
func JSONArg(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}

	return string(raw)
}

// NullTime передаёт время как параметр, а нулевое значение как NULL.
func NullTime(at time.Time) any {
	if at.IsZero() {
		return nil
	}

	return at
}

// JSONValue заменяет JSON null пустым значением колонки.
func JSONValue(value any, empty string) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	if string(raw) == "null" {
		return empty, nil
	}
	return string(raw), nil
}

// OfferKeyColumns сохраняет порядок пар ключей в двух SQL-массивах.
func OfferKeyColumns(keys []ids.OfferID) ([]string, []string) {
	tenants := make([]string, 0, len(keys))
	products := make([]string, 0, len(keys))
	for _, key := range keys {
		tenants = append(tenants, string(key.Tenant))
		products = append(products, string(key.Product))
	}
	return tenants, products
}
