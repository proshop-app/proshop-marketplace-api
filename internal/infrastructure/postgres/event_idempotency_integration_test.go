//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
)

func TestEventDecisionCacheReplaysUntilExpiryAndReplacesExpired(t *testing.T) {
	uow := postgres.NewUnitOfWork(testPool(t))
	now := at(0)
	const key = "test-event-decision"
	value := ports.EventDecision{
		Fingerprint: "first",
		Result:      ports.ParkedEvent{Topic: "test-topic", Offset: 42, Value: []byte("payload")},
		ExpiresAt:   now.Add(time.Hour),
	}
	ctx := context.Background()
	for range 2 {
		err := uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
			repo := tx.Parked()
			cached, found, err := repo.Decision(ctx, key, now)
			if err != nil {
				return err
			}
			if found {
				return fmt.Errorf("ожидался промах, найден ответ %+v", cached)
			}
			return repo.SaveDecision(ctx, key, value)
		})
		if err != nil {
			t.Fatal(err)
		}
		err = uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
			replay, found, err := tx.Parked().Decision(ctx, key, value.ExpiresAt.Add(-time.Microsecond))
			if err != nil {
				return err
			}
			if !found || !reflect.DeepEqual(replay, value) {
				return fmt.Errorf("ожидался ответ %+v, получен %+v, найдено %t", value, replay, found)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		now = value.ExpiresAt
		value.Fingerprint = "second"
		value.ExpiresAt = now.Add(time.Hour)
	}
}
