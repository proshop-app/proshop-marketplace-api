package core

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

// poolRouter выбирает пул операции: единственный пул или пул класса нагрузки из контекста.
type poolRouter interface {
	route(ctx context.Context) *ClassPool
}

// ClassPool — пул одного класса нагрузки и его сроки. Сроки — свойство пула, а не
// параметры соединения: через пулер их задаёт роль класса, и восстановить их из
// параметров нельзя. Адаптер database/sql один на весь срок пула: без простаивающих
// соединений он не удерживает соединения pgxpool, а операция не создаёт свой *sql.DB
// с горутиной открытия соединений.
type ClassPool struct {
	pool   *pgxpool.Pool
	db     *sql.DB
	budget Budget
}

// ConnectionSource разделяет кэши ORM, но не удерживает соединения вне операции.
type ConnectionSource struct {
	pools       poolRouter
	ormOnce     sync.Once
	ormTemplate *gorm.DB
	ormError    error
}

// Connection держит транзакцию pgx и сеанс GORM на одном соединении.
type Connection struct {
	orm        *gorm.DB
	connection *sql.Conn
	scope      context.Context
	tx         pgx.Tx
}

// Single — пул, открытый напрямую (Open, OpenCommand: CLI и тесты), со сроками из
// параметров его соединений.
func Single(pool *pgxpool.Pool) *ClassPool {
	return newClassPool(pool, poolBudget(pool))
}

// NewConnectionSource создаёт источник соединений одного класса.
func NewConnectionSource(pool *ClassPool) *ConnectionSource {
	return &ConnectionSource{pools: pool}
}

// NewRoutedConnectionSource выбирает пул по классу нагрузки из контекста.
func NewRoutedConnectionSource(pools *Pools) *ConnectionSource {
	return &ConnectionSource{pools: pools}
}

func newClassPool(pool *pgxpool.Pool, budget Budget) *ClassPool {
	return &ClassPool{pool: pool, db: stdlib.OpenDBFromPool(pool), budget: budget}
}

func (p *ClassPool) route(context.Context) *ClassPool { return p }

func (s *ConnectionSource) open(ctx context.Context, pool *ClassPool) (*Connection, error) {
	connection, err := pool.db.Conn(ctx)
	if err != nil {
		return nil, err
	}

	result := &Connection{connection: connection}
	orm, err := s.session(ctx, connection)
	if err != nil {
		result.Close(ctx)

		return nil, err
	}
	result.orm = orm

	return result, nil
}

// Begin берёт соединение нужного класса и начинает транзакцию в пределах его срока.
func (s *ConnectionSource) Begin(ctx context.Context) (*Connection, context.Context, context.CancelFunc, error) {
	pool := s.pools.route(ctx)
	ctx, cancel := context.WithTimeout(ctx, pool.budget.Transaction)
	var connection *Connection
	defer func() {
		if connection == nil {
			cancel()
		}
	}()
	connection, err := s.begin(ctx, pool)
	if err != nil {
		return nil, nil, nil, err
	}

	return connection, ctx, cancel, nil
}

func (s *ConnectionSource) begin(ctx context.Context, pool *ClassPool) (*Connection, error) {
	connection, err := s.open(ctx, pool)
	if err != nil {
		return nil, err
	}

	defer func() {
		if connection.tx == nil {
			connection.Close(ctx)
		}
	}()

	// Сеанс оставшихся репозиториев выполняет SQL через тот же sql.Conn.
	err = withNativeDriver(connection.connection, errSQLFailure, func(conn *pgx.Conn) error {
		connection.tx, err = conn.Begin(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}

	connection.scope = ctx
	return connection, nil
}

// WithConnection выполняет операцию на соединении пула с общим сроком класса.
func (s *ConnectionSource) WithConnection(ctx context.Context, run func(context.Context, *gorm.DB) error) error {
	pool := s.pools.route(ctx)
	ctx, cancel := context.WithTimeout(ctx, pool.budget.Transaction)
	defer cancel()
	connection, err := s.open(ctx, pool)
	if err != nil {
		return err
	}
	defer connection.Close(ctx)

	return connection.Failure(ctx, run(ctx, connection.orm))
}

func (s *ConnectionSource) session(ctx context.Context, connection *sql.Conn) (*gorm.DB, error) {
	s.ormOnce.Do(func() {
		dialector := &gormpostgres.Dialector{Config: &gormpostgres.Config{Conn: connection}}
		s.ormTemplate, s.ormError = gorm.Open(dialector, &gorm.Config{
			// Транзакцией управляет UnitOfWork; отдельная запись не открывает свою.
			SkipDefaultTransaction: true,
			DisableAutomaticPing:   true,
			QueryFields:            true,
			// SQL с персональными данными не должен попадать в журнал ORM.
			Logger: logger.Default.LogMode(logger.Silent),
		})
		if s.ormError == nil {
			// Шаблон хранит общие кэши схем и callbacks, а не первое соединение.
			s.ormTemplate.ConnPool = nil
			s.ormTemplate.Statement.ConnPool = nil
			dialector.Conn = nil
		}
	})
	if s.ormError != nil {
		return nil, s.ormError
	}

	orm := s.ormTemplate.Session(&gorm.Session{
		NewDB:   true,
		Context: ctx,
	})
	orm.ConnPool = connection
	orm.Statement.ConnPool = connection

	return orm, nil
}

// ORM возвращает сеанс GORM этого соединения.
func (connection *Connection) ORM() *gorm.DB {
	return connection.orm
}

// Failure классифицирует ошибку операции на соединении. Обрыв соединения (перезапуск пулера или
// базы, сеть) без своего класса — ErrUnavailable: вызывающие повторяют временный сбой
// (errs.RetryKindOf), а не считают его внутренней ошибкой. Ошибка со своим классом
// остаётся как есть, как и истёкший срок операции: pgx закрывает соединение и при отмене.
func (connection *Connection) Failure(ctx context.Context, err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if _, classified := errs.As(err); classified || !connection.lost(ctx) {
		return err
	}
	return ErrUnavailable.Wrap(err)
}

// lost — соединение закрыто драйвером: pgx закрывает его при потере связи и FATAL
// сервера. database/sql, не отдающий соединение, тоже значит, что оно потеряно.
func (connection *Connection) lost(ctx context.Context) bool {
	lost := true
	err := connection.connection.Raw(func(driverConn any) error {
		conn, ok := driverConn.(*stdlib.Conn)
		lost = !ok || conn.Conn().IsClosed()
		return nil
	})
	if err != nil && !errors.Is(err, sql.ErrConnDone) {
		slog.ErrorContext(ctx, "Не удалось проверить соединение PostgreSQL", "err", err)
	}
	return lost
}

// Close возвращает соединение пулу. Повторное закрытие после commit допустимо.
func (connection *Connection) Close(ctx context.Context) {
	if err := connection.connection.Close(); err != nil && !errors.Is(err, sql.ErrConnDone) {
		slog.ErrorContext(ctx, "Не удалось вернуть соединение PostgreSQL в пул", "err", err)
	}
}
