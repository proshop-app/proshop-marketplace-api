//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/pgtest"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

// TestBuyerLoginSQL фиксирует команды и транзакции входа нового покупателя.
func TestBuyerLoginSQL(t *testing.T) {
	ctx := context.Background()
	counter := &checkoutQueryCounter{}
	uow := postgres.NewUnitOfWork(tracedSQLPool(t, pgtest.Pool(t), counter))
	now := fake.NewClock(at(0))
	calls := fake.NewCalls()
	auth := appbuyer.NewAuth(
		uow,
		calls,
		fake.NewIdentityTokens(now),
		fake.NewLimiter(),
		&fake.IDs{},
		now,
		appbuyer.AuthConfig{
			ChallengeTTL:  time.Minute,
			CheckInterval: time.Nanosecond,
			PhoneLimit:    appbuyer.Limit{Count: 10, Window: time.Minute},
		},
	)

	counter.reset()
	challenge, err := auth.StartLogin(ctx, "+7 925 123 45 67", "")
	if err != nil {
		t.Fatal(err)
	}
	counter.assert(t, "вход: начало", map[string]int{"BEGIN": 1, "COMMIT": 1, "INSERT": 1})

	calls.Set("ref-1", buyer.CallConfirmed)
	counter.reset()
	result, err := auth.CheckLogin(ctx, challenge.ID)
	if err != nil || result.Session == nil || result.Challenge.Status != buyer.ChallengeUsed {
		t.Fatalf("проверка входа: состояние=%s, ошибка=%v", result.Challenge.Status, err)
	}
	confirmed := map[string]int{"BEGIN": 3, "COMMIT": 3, "SELECT": 4, "UPDATE": 2, "INSERT": 1}
	counter.assert(t, "вход: подтверждение нового покупателя", confirmed)
}

// TestBuyerUnexpectedPrimaryKey сохраняет внутренний класс у конфликта по идентификатору.
func TestBuyerUnexpectedPrimaryKey(t *testing.T) {
	uow := postgres.NewUnitOfWork(testPool(t))
	seedBuyer(t, uow, buyerA, "79251234567")
	err := do(t, uow, func(ctx context.Context, tx ports.Tx) error {
		return tx.Buyers().Add(ctx, buyer.New(buyerA, "79257654321", at(0)))
	})
	if errs.CodeOf(err) != errs.Internal || !core.IsUnique(err, "buyers_pkey") {
		t.Fatalf("первичный ключ должен остаться внутренней ошибкой с причиной PostgreSQL: %v", err)
	}
}
