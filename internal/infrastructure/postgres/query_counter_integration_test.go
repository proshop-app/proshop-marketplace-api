//go:build integration

package postgres_test

import (
	"context"
	"maps"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type checkoutQueryCounter struct {
	mu     sync.Mutex
	counts map[string]int
	// keep — запоминать тексты команд для проверки их вида, не только числа.
	keep bool
	sqls []string
}

// TraceQueryStart учитывает класс команды PostgreSQL.
func (c *checkoutQueryCounter) TraceQueryStart(
	ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData,
) context.Context {
	words := strings.Fields(data.SQL)
	if len(words) > 0 {
		c.mu.Lock()
		c.counts[strings.ToUpper(words[0])]++
		if c.keep {
			c.sqls = append(c.sqls, data.SQL)
		}
		c.mu.Unlock()
	}
	return ctx
}

// TraceQueryEnd завершает наблюдение pgx.
func (c *checkoutQueryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (c *checkoutQueryCounter) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.counts = make(map[string]int)
	c.sqls = nil
}

func (c *checkoutQueryCounter) remember(keep bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.keep = keep
}

func (c *checkoutQueryCounter) statements() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.sqls...)
}

func (c *checkoutQueryCounter) log(t *testing.T, action string) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	total := 0
	for _, count := range c.counts {
		total += count
	}
	t.Logf(
		"SQL %s: total=%d SELECT=%d INSERT=%d UPDATE=%d DELETE=%d BEGIN=%d COMMIT=%d other=%v",
		action,
		total,
		c.counts["SELECT"],
		c.counts["INSERT"],
		c.counts["UPDATE"],
		c.counts["DELETE"],
		c.counts["BEGIN"],
		c.counts["COMMIT"],
		c.counts,
	)
}

func tracedSQLPool(t *testing.T, pool *pgxpool.Pool, counter *checkoutQueryCounter) *pgxpool.Pool {
	t.Helper()
	cfg := pool.Config()
	counter.reset()
	cfg.ConnConfig.Tracer = counter
	traced, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	return traced
}

func (c *checkoutQueryCounter) assert(t *testing.T, action string, want map[string]int) {
	t.Helper()
	c.log(t, action)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !maps.Equal(c.counts, want) {
		t.Errorf("SQL %s: получено %v, ожидалось %v", action, c.counts, want)
	}
}
