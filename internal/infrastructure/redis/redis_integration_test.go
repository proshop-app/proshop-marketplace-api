//go:build integration

package redis_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/redis"
)

func prefix() string {
	return fmt.Sprintf("test%d:", time.Now().UnixNano())
}

func connect(t *testing.T) (*redis.Limiter, func(string) time.Duration) {
	t.Helper()

	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		url = "redis://localhost:26379/0"
	}

	client, err := redis.Open(context.Background(), url)
	if err != nil {
		t.Fatalf("Redis для тестов: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	p := prefix()
	ttl := func(key string) time.Duration { return client.PTTL(context.Background(), p+key).Val() }

	return redis.NewLimiter(client, p), ttl
}

func TestLimiter(t *testing.T) {
	limiter, ttl := connect(t)
	ctx := context.Background()

	for i := range 3 {
		if ok, _, err := limiter.Allow(ctx, "login:phone:7925", 3, time.Minute); err != nil || !ok {
			t.Fatalf("попытка %d в пределах лимита: %v %v", i, ok, err)
		}
	}

	ok, retry, err := limiter.Allow(ctx, "login:phone:7925", 3, time.Minute)
	if err != nil || ok || retry <= 0 || retry > time.Minute {
		t.Fatalf("лимит исчерпан до конца окна: %v %s %v", ok, retry, err)
	}
	if left := ttl("ratelimit:login:phone:7925"); left <= 0 {
		t.Fatalf("у счётчика есть срок жизни: %s", left)
	}

	if ok, _, _ := limiter.Allow(ctx, "login:phone:other", 3, time.Minute); !ok {
		t.Fatal("другой ключ — свой счётчик")
	}

	if ok, _, _ := limiter.Allow(ctx, "short", 1, 50*time.Millisecond); !ok {
		t.Fatal("первая попытка")
	}
	time.Sleep(120 * time.Millisecond)
	if ok, _, _ := limiter.Allow(ctx, "short", 1, 50*time.Millisecond); !ok {
		t.Fatal("после окна счётчик начинается заново")
	}
}

func TestLimiterChargesWholeBatchInOneWindow(t *testing.T) {
	limiter, _ := connect(t)
	ctx := context.Background()
	key := "promotion:events:address"
	if allowed, _, err := limiter.AllowN(ctx, key, 5, time.Minute, 3); err != nil || !allowed {
		t.Fatal(allowed, err)
	}
	if allowed, _, err := limiter.AllowN(ctx, key, 5, time.Minute, 2); err != nil || !allowed {
		t.Fatal(allowed, err)
	}
	if allowed, _, err := limiter.Allow(ctx, key, 5, time.Minute); err != nil || allowed {
		t.Fatal(allowed, err)
	}
}
