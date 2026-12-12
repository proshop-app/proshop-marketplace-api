// Package core открывает пулы и прямые сеансы PostgreSQL и связывает GORM с pgx.
package core

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// connectTimeout — срок установки соединения, если адрес не задал свой.
const connectTimeout = 5 * time.Second

// Open — пул прямых соединений с проверкой связи; сроки budget задаются каждому
// соединению параметрами запуска.
func Open(ctx context.Context, url string, maxConns int32, budget Budget) (*pgxpool.Pool, error) {
	if err := validateBudget(budget); err != nil {
		return nil, err
	}
	cfg, err := poolConfig(url, maxConns)
	if err != nil {
		return nil, err
	}
	applyBudget(cfg, budget)

	return connect(ctx, cfg, ping)
}

// openPooled — пул класса через пулер в режиме транзакций под ролью класса. Параметры
// запуска пулер не передаёт серверу, поэтому сроки задаёт роль (ALTER ROLE … SET), а
// старт сверяет их с budget: без совпадения гарантия сроков класса не держится.
func openPooled(ctx context.Context, url string, config PoolConfig) (*pgxpool.Pool, error) {
	if err := validateBudget(config.Budget); err != nil {
		return nil, err
	}
	cfg, err := poolConfig(url, config.MaxConns)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.User = config.User
	cfg.ConnConfig.Password = config.Password

	return connect(ctx, cfg, func(ctx context.Context, pool *pgxpool.Pool) error {
		return verifyRoleBudget(ctx, pool, config.Budget)
	})
}

func ping(ctx context.Context, pool *pgxpool.Pool) error {
	if err := pool.Ping(ctx); err != nil {
		return ErrUnavailable.Wrap(err)
	}
	return nil
}

func poolConfig(url string, maxConns int32) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("адрес базы: %w", err)
	}
	cfg.MaxConns = maxConns
	if cfg.ConnConfig.ConnectTimeout <= 0 {
		cfg.ConnConfig.ConnectTimeout = connectTimeout
	}
	return cfg, nil
}

// connect открывает пул и проверяет его первым соединением; неудача закрывает пул.
func connect(
	ctx context.Context,
	cfg *pgxpool.Config,
	check func(context.Context, *pgxpool.Pool) error,
) (*pgxpool.Pool, error) {
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, ErrUnavailable.Wrap(err)
	}
	if err := check(ctx, pool); err != nil {
		pool.Close()

		return nil, err
	}

	return pool, nil
}
