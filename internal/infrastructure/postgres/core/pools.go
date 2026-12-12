package core

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

// commandConnections — пул служебной команды (миграции, таксономия, реестр, отчёты):
// она работает последовательно, второе соединение — под блокировку миграций goose.
const commandConnections = 2

// PoolConfig задаёт размер и сроки пула. User и Password задают роль класса за пулером.
type PoolConfig struct {
	// MaxConns ограничивает число соединений класса.
	MaxConns int32
	// Budget задаёт сроки SQL и всей операции.
	Budget Budget
	// User задаёт роль класса в PostgreSQL.
	User string
	// Password задаёт пароль роли класса.
	Password string
}

// Pools — отдельный пул PostgreSQL на класс нагрузки. Размер пула — жёсткая квота
// класса: волна приёма и фоновая работа ждут соединения своего пула и не занимают
// соединения запросов покупателей. Операция берёт пул по классу из контекста.
type Pools struct {
	classes map[ports.DatabaseClass]*ClassPool
}

// OpenPools открывает прямой пул каждого класса со сроками в параметрах соединения.
func OpenPools(ctx context.Context, url string, configs map[ports.DatabaseClass]PoolConfig) (*Pools, error) {
	return openPools(ctx, url, configs, openDirectClass)
}

// OpenPooledPools открывает пулы через транзакционный пулер под ролями классов.
func OpenPooledPools(ctx context.Context, url string, configs map[ports.DatabaseClass]PoolConfig) (*Pools, error) {
	return openPools(ctx, url, configs, openPooled)
}

func openDirectClass(ctx context.Context, url string, config PoolConfig) (*pgxpool.Pool, error) {
	return Open(ctx, url, config.MaxConns, config.Budget)
}

func openPools(
	ctx context.Context,
	url string,
	configs map[ports.DatabaseClass]PoolConfig,
	open func(context.Context, string, PoolConfig) (*pgxpool.Pool, error),
) (*Pools, error) {
	classes := [...]ports.DatabaseClass{
		ports.DatabaseRead,
		ports.DatabaseCheckout,
		ports.DatabaseWrite,
		ports.DatabaseIngestion,
		ports.DatabaseBackground,
		ports.DatabaseOrders,
	}
	pools := &Pools{classes: make(map[ports.DatabaseClass]*ClassPool, len(classes))}
	for _, class := range classes {
		config, ok := configs[class]
		if !ok {
			pools.Close()
			return nil, fmt.Errorf("нет настроек пула класса %d", class)
		}
		pool, err := open(ctx, url, config)
		if err != nil {
			pools.Close()
			return nil, err
		}
		pools.classes[class] = newClassPool(pool, config.Budget)
	}
	return pools, nil
}

// OpenCommand — пул служебной команды со сроками обслуживания budget; адрес — прямой:
// миграции и блокировки команд держат состояние сеанса.
func OpenCommand(ctx context.Context, url string, budget Budget) (*pgxpool.Pool, error) {
	return Open(ctx, url, commandConnections, budget)
}

// Class — пул класса для хранилищ одного класса нагрузки.
func (p *Pools) Class(class ports.DatabaseClass) *ClassPool {
	return p.classes[class]
}

// Native возвращает pgx-пул этого же класса для операций на pgx.
func (p *ClassPool) Native() *pgxpool.Pool {
	return p.pool
}

// Ping проверяет связь через пул класса из контекста: готовность — пулом
// запросов покупателей, приём — своим.
func (p *Pools) Ping(ctx context.Context) error {
	return p.route(ctx).pool.Ping(ctx)
}

// Close закрывает адаптеры database/sql и пулы.
func (p *Pools) Close() {
	for _, pool := range p.classes {
		if err := pool.db.Close(); err != nil {
			slog.Error("Не удалось закрыть адаптер пула PostgreSQL", "err", err)
		}
		pool.pool.Close()
	}
}

func (p *Pools) route(ctx context.Context) *ClassPool {
	return p.classes[ports.DatabaseClassFrom(ctx)]
}
