// Package redis — хранилища и лимиты частоты в Redis. У каждого
// ключа есть срок жизни: память Redis не растёт без предела.
package redis

import (
	"context"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

// ErrUnavailable — Redis недоступен.
var ErrUnavailable = errs.New(errs.Unavailable, "redis.unavailable", "хранилище сессий недоступно")

// fixedWindow — счётчик окна: первая попытка заводит ключ со сроком окна.
var fixedWindow = goredis.NewScript(`
local n = tonumber(ARGV[2])
local count = redis.call('INCRBY', KEYS[1], n)
if count == n then
  redis.call('PEXPIRE', KEYS[1], ARGV[1])
end
return {count, redis.call('PTTL', KEYS[1])}
`)

// Limiter — лимиты частоты фиксированным окном.
type Limiter struct {
	client *goredis.Client
	prefix string
}

// NewClient проверяет адрес без подключения: временный отказ Redis не блокирует запуск публичного API.
func NewClient(url string) (*goredis.Client, error) {
	options, err := goredis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("адрес Redis: %w", err)
	}
	// go-redis по умолчанию заменяет контекст на Background при сетевом I/O.
	// Запрещаем также отключать сроки через URL: у каждой команды есть бюджет.
	if options.ReadTimeout < 0 || options.WriteTimeout < 0 || options.DialTimeout < 0 {
		return nil, fmt.Errorf("сетевые сроки Redis должны быть положительными")
	}
	options.ContextTimeoutEnabled = true
	return goredis.NewClient(options), nil
}

// Open — клиент с проверкой связи; prefix отделяет ключи маркетплейса.
func Open(ctx context.Context, url string) (*goredis.Client, error) {
	client, err := NewClient(url)
	if err != nil {
		return nil, err
	}

	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()

		return nil, ErrUnavailable.Wrap(err)
	}

	return client, nil
}

// NewLimiter — лимиты с префиксом ключей.
func NewLimiter(client *goredis.Client, prefix string) *Limiter {
	return &Limiter{client: client, prefix: prefix + "ratelimit:"}
}

// Allow засчитывает попытку атомарно.
func (l *Limiter) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, time.Duration, error) {
	return l.AllowN(ctx, key, limit, window, 1)
}

// AllowN расходует несколько попыток за одно обращение к Redis.
func (l *Limiter) AllowN(
	ctx context.Context,
	key string,
	limit int,
	window time.Duration,
	n int,
) (bool, time.Duration, error) {
	result, err := fixedWindow.Run(ctx, l.client, []string{l.prefix + key}, window.Milliseconds(), n).Int64Slice()
	if err != nil {
		return false, 0, ErrUnavailable.Wrap(err)
	}

	count, ttl := result[0], time.Duration(result[1])*time.Millisecond
	if count > int64(limit) {
		return false, ttl, nil
	}

	return true, 0, nil
}
