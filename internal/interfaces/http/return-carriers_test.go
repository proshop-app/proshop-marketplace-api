package http_test

import (
	"context"
	"net/http"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	appreturns "github.com/proshop-app/proshop-marketplace/internal/application/returns"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	transport "github.com/proshop-app/proshop-marketplace/internal/interfaces/http"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type carrierShop struct {
	ports.SellerReturns
	carriers    []delivery.Carrier
	calls       atomic.Int32
	pickupCalls atomic.Int32
}

type countedReturnGroups struct {
	*fake.Store
	calls atomic.Int32
}

func (s *carrierShop) ReturnCarriers(
	_ context.Context, address returns.Address, buyer ids.UUID,
) ([]delivery.Carrier, error) {
	s.calls.Add(1)
	if address.TenantID != "t1" || address.GroupID != "t1" || address.ExternalCheckoutID == "" || buyer == "" {
		return nil, returns.ErrNotFound
	}
	return s.carriers, nil
}

func (s *carrierShop) ReturnPickupPoints(
	_ context.Context, address returns.Address, _ ids.UUID, _ ports.ReturnPickupQuery,
) (ports.ReturnPickupPage, error) {
	s.pickupCalls.Add(1)
	if address.TenantID != "t1" {
		return ports.ReturnPickupPage{}, returns.ErrNotFound
	}
	return ports.ReturnPickupPage{Items: []returns.PickupPoint{}}, nil
}

func (s *countedReturnGroups) BuyerGroup(
	ctx context.Context, buyer, purchase ids.UUID, tenant ids.TenantID,
) (returns.Address, error) {
	s.calls.Add(1)
	return s.Store.BuyerGroup(ctx, buyer, purchase, tenant)
}

func TestReturnCarriersByOwner(t *testing.T) {
	for _, tc := range []struct {
		name     string
		carriers []delivery.Carrier
		want     []any
	}{
		{name: "Список", carriers: []delivery.Carrier{"cdek"}, want: []any{"cdek"}},
		{name: "Пустой список", carriers: []delivery.Carrier{}, want: []any{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := fake.NewStore()
			shop := &carrierShop{carriers: tc.carriers}
			e := returnFulfillmentEnv(t, store, shop)
			cookie := e.login(t)
			buyer := ids.UUID(e.session(t, http.MethodGet, "/api/v1/me", "", cookie).body["id"].(string))
			root, _ := seedFulfillmentReturn(t, store, fulfillmentPurchase, buyer)
			path := root + "/carriers/t1"
			got := e.session(t, http.MethodGet, path, "", cookie, "X-Marketplace-Money-Unit", "")
			want := map[string]any{"returnCarriers": tc.want}
			if got.status != http.StatusOK || got.header.Get("Cache-Control") != "private, no-store" ||
				!reflect.DeepEqual(got.body, want) {
				t.Fatalf("перевозчики: %+v", got)
			}
			otherPurchase := ids.UUIDFromSHA256("foreign-purchase")
			foreign, _ := seedFulfillmentReturn(t, store, otherPurchase, ids.UUIDFromSHA256("b"))
			got = e.session(t, http.MethodGet, foreign+"/carriers/t1", "", cookie)
			if got.status != http.StatusNotFound || shop.calls.Load() != 1 {
				t.Fatalf("чужая покупка: код %d, вызовов магазина %d", got.status, shop.calls.Load())
			}
		})
	}
}

func TestReturnReadLimitIsSharedByRoutesAndIsolatedByBuyer(t *testing.T) {
	store := &countedReturnGroups{Store: fake.NewStore()}
	shop := &carrierShop{carriers: []delivery.Carrier{"cdek"}}
	limiter := fake.NewLimiter()
	limiter.RetryAfter = 1700 * time.Millisecond
	tokens := fake.NewIdentityTokens(fake.NewClock(time.Now()))
	e := identityEnv(t, tokens, func(deps *transport.Deps) {
		deps.Returns.Service = appreturns.NewService(store, store, shop, limiter, nil)
	})
	rootA, tokenA := seedReturnReadBuyer(t, store.Store, tokens, fulfillmentPurchase, ids.UUIDFromSHA256("a"))
	purchaseB := ids.UUIDFromSHA256("purchase-b")
	rootB, tokenB := seedReturnReadBuyer(t, store.Store, tokens, purchaseB, ids.UUIDFromSHA256("b"))
	const pickupPath = "/pickup-points/t1?carrier=cdek&city=City"
	points := rootA + pickupPath
	for range 8 {
		if got := e.session(t, http.MethodGet, points, "", tokenA); got.status != http.StatusOK {
			t.Fatalf("допущенное чтение покупателя А: %+v", got)
		}
	}
	for _, path := range []string{points, rootA + "/carriers/t1"} {
		got := e.session(t, http.MethodGet, path, "", tokenA)
		if got.status != http.StatusTooManyRequests || errorCode(got) != "returns.rate_limit" ||
			got.body["error"].(map[string]any)["message"] != "Слишком много запросов возврата. Повторите через 2s" {
			t.Fatalf("отказ покупателю А: %+v", got)
		}
	}
	if store.calls.Load() != 8 || shop.pickupCalls.Load() != 8 || shop.calls.Load() != 0 {
		t.Fatal("отклонённый запрос дошёл до чтения покупки или до магазина")
	}
	got := e.session(t, http.MethodGet, rootB+pickupPath, "", tokenB)
	if got.status != http.StatusOK || store.calls.Load() != 9 || shop.pickupCalls.Load() != 9 {
		t.Fatalf("чтение покупателя Б у того же магазина: %+v", got)
	}
}

func seedReturnReadBuyer(
	t *testing.T, store *fake.Store, tokens *fake.IdentityTokens, purchase, buyer ids.UUID,
) (string, string) {
	t.Helper()
	root, _ := seedFulfillmentReturn(t, store, purchase, buyer)
	access, err := tokens.Open(context.Background(), string(buyer))
	if err != nil {
		t.Fatal(err)
	}
	return root, access.Token
}
