package core

import (
	"context"
	"database/sql"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// rawPlaceholder передаёт GORM одно выражение, которое строит исходный SQL PostgreSQL.
const rawPlaceholder = "?"

// postgresStatement сохраняет нумерованные параметры PostgreSQL без раскрытия
// массивов и разбора JSONB-операторов ?/@ как плейсхолдеров ORM.
type postgresStatement struct {
	query string
	args  []any
}

// Build записывает SQL и передаёт драйверу значения параметров.
func (statement postgresStatement) Build(builder clause.Builder) {
	if _, err := builder.WriteString(statement.query); err != nil {
		_ = builder.AddError(err)
		return
	}
	for _, argument := range statement.args {
		// Безымянный NamedArg добавляет bound value без нового плейсхолдера.
		builder.AddVar(builder, sql.Named("", argument))
	}
}

// RawSQL передаёт запрос PostgreSQL в GORM с исходной нумерацией параметров.
func RawSQL(ctx context.Context, db *gorm.DB, query string, args ...any) *gorm.DB {
	return db.WithContext(ctx).Raw(rawPlaceholder, postgresStatement{
		query: query,
		args:  args,
	})
}

// ExecSQL выполняет SQL PostgreSQL и возвращает число изменённых строк.
func ExecSQL(ctx context.Context, db *gorm.DB, query string, args ...any) (int64, error) {
	result := db.WithContext(ctx).Exec(rawPlaceholder, postgresStatement{
		query: query,
		args:  args,
	})

	return result.RowsAffected, result.Error
}

// SendBatch выполняет пачку на соединении текущей транзакции GORM.
func SendBatch(
	ctx context.Context,
	db *gorm.DB,
	batch *pgx.Batch,
	consume func(pgx.BatchResults) error,
) error {
	value, ok := db.Get(batchConnectionKey)
	if !ok {
		return errBatchConnection
	}
	connection, ok := value.(*sql.Conn)
	if !ok {
		return errBatchConnection
	}

	return sendConnectionBatch(ctx, connection, batch, consume)
}

func sendConnectionBatch(
	ctx context.Context,
	connection *sql.Conn,
	batch *pgx.Batch,
	consume func(pgx.BatchResults) error,
) error {
	// Raw держит mutex драйвера до закрытия пачки, исключая гонку с автоматическим rollback.
	var panicValue any
	err := connection.Raw(func(value any) error {
		// Паника выходит из Raw после освобождения mutex, до попытки отката транзакции.
		defer func() {
			panicValue = recover()
		}()
		conn, ok := value.(*stdlib.Conn)
		if !ok {
			return errBatchConnection
		}
		return consumeBatch(ctx, conn.Conn().SendBatch(ctx, batch), consume)
	})
	if panicValue != nil {
		panic(panicValue)
	}

	return err
}

func consumeBatch(ctx context.Context, results pgx.BatchResults, consume func(pgx.BatchResults) error) (err error) {
	returned := false
	defer func() {
		closeErr := results.Close()
		if closeErr == nil {
			return
		}
		if returned && err == nil {
			err = closeErr
			return
		}
		slog.ErrorContext(ctx, "Не удалось закрыть пачку PostgreSQL после прерванного чтения", "err", closeErr)
	}()

	err = consume(results)
	returned = true
	return err
}
