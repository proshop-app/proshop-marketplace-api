package http_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	appreturns "github.com/proshop-app/proshop-marketplace/internal/application/returns"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	transport "github.com/proshop-app/proshop-marketplace/internal/interfaces/http"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const fulfillmentPurchase ids.UUID = "10000000-0000-4000-8000-000000000001"

type pickupShop struct {
	ports.SellerReturns
	requests chan ports.ReturnPickupQuery
}

func (s pickupShop) ReturnPickupPoints(
	_ context.Context, address returns.Address, buyer ids.UUID, query ports.ReturnPickupQuery,
) (ports.ReturnPickupPage, error) {
	if address.TenantID != "t1" || address.GroupID != "t1" ||
		address.ExternalCheckoutID != string(fulfillmentPurchase)+":t1" || buyer == "" {
		return ports.ReturnPickupPage{}, returns.ErrNotFound
	}
	s.requests <- query
	return ports.ReturnPickupPage{
		Items:      []returns.PickupPoint{},
		NextCursor: "continue_1",
	}, nil
}

func TestReturnPickupPointsByOwner(t *testing.T) {
	store := fake.NewStore()
	shop := pickupShop{requests: make(chan ports.ReturnPickupQuery, 5)}
	e := returnFulfillmentEnv(t, store, shop)
	cookie := e.login(t)
	buyer := ids.UUID(e.session(t, http.MethodGet, "/api/v1/me", "", cookie).body["id"].(string))
	root, _ := seedFulfillmentReturn(t, store, fulfillmentPurchase, buyer)
	const otherPurchase ids.UUID = "10000000-0000-4000-8000-000000000002"
	const otherBuyer ids.UUID = "10000000-0000-4000-8000-000000000003"
	otherRoot, _ := seedFulfillmentReturn(t, store, otherPurchase, otherBuyer)
	path := root + "/pickup-points/t1?carrier=cdek&city=City&cursor=page_1"
	response := e.session(t, http.MethodGet, path, "", cookie, "X-Marketplace-Money-Unit", "")
	if response.status != http.StatusOK || response.body["nextCursor"] != "continue_1" ||
		len(response.body["items"].([]any)) != 0 || response.header.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("страница точек: %+v", response)
	}
	if len(shop.requests) != 1 {
		t.Fatalf("ожидался один запрос к продавцу, получено %d", len(shop.requests))
	}
	if query := <-shop.requests; query.Limit != 20 || query.Cursor != "page_1" || query.Carrier != "cdek" {
		t.Fatalf("запрос продавцу: %+v", query)
	}
	for _, tc := range []struct {
		path   string
		status int
		code   string
	}{
		{path: path + "&limit=51", status: 400, code: "returns.invalid_input"},
		{path: path + "&buyerId=other", status: 400, code: "returns.invalid_input"},
		{
			path:   "/api/v1/checkout/invalid/returns/pickup-points/t1?carrier=cdek&city=City",
			status: 404,
			code:   "returns.not_found",
		},
		{path: root + "/pickup-points/t2?carrier=cdek&city=City", status: 404, code: "returns.not_found"},
		{path: otherRoot + "/pickup-points/t1?carrier=cdek&city=City", status: 404, code: "returns.not_found"},
	} {
		got := e.session(t, http.MethodGet, tc.path, "", cookie)
		if got.status != tc.status || errorCode(got) != tc.code || len(shop.requests) != 0 {
			t.Fatalf("ответ без запроса продавцу: %+v, вызовов %d", got, len(shop.requests))
		}
	}
}

func TestReturnSubmissionRejectsTopLevelPickupPoint(t *testing.T) {
	e := returnFulfillmentEnv(t, fake.NewStore(), nil)
	cookie := e.login(t)
	path := "/api/v1/checkout/" + string(fulfillmentPurchase) + "/returns"
	const body = `{"reason":"defect","pickupPoint":{"id":"old","address":"Адрес"},` +
		`"groups":[{"tenantId":"t1","items":[{"itemId":"p1","quantity":1}],` +
		`"pickupPoint":{"id":"pv1","address":"Адрес","carrier":"cdek"}}]}`
	got := e.session(t, http.MethodPost, path, body, cookie, "Idempotency-Key", string(fulfillmentPurchase))
	if got.status != http.StatusBadRequest || errorCode(got) != "http.invalid_body" {
		t.Fatalf("ответ на подачу с общим ПВЗ: %+v", got)
	}
}

func TestReturnFulfillmentBuyerViews(t *testing.T) {
	store := fake.NewStore()
	e := returnFulfillmentEnv(t, store, nil)
	cookie := e.login(t)
	buyer := ids.UUID(e.session(t, http.MethodGet, "/api/v1/me", "", cookie).body["id"].(string))
	root, id := seedFulfillmentReturn(t, store, fulfillmentPurchase, buyer)
	card := e.session(t, http.MethodGet, root+"/t1/"+string(id), "", cookie)
	if card.status != http.StatusOK || card.body["shippingPayer"] != "store" ||
		card.body["shipmentCreation"].(map[string]any)["state"] != "registered" {
		t.Fatalf("карточка: %+v", card)
	}
	shipment := card.body["shipment"].(map[string]any)
	if shipment["number"] != "N1" || shipment["handover"].(map[string]any)["code"] != "C1" {
		t.Fatalf("реквизиты сдачи: %+v", shipment)
	}
	list := e.session(t, http.MethodGet, root, "", cookie)
	if list.status != http.StatusOK {
		t.Fatalf("список: %+v", list)
	}
	item := list.body["items"].([]any)[0].(map[string]any)
	if item["shipmentStatus"] != "created" || item["shipment"] != nil || item["receipt"] != nil ||
		item["pickupPoint"] != nil || item["shipmentCreation"] != nil {
		t.Fatalf("компактная сводка: %+v", item)
	}
}

func returnFulfillmentEnv(t *testing.T, store *fake.Store, shop ports.SellerReturns) *env {
	t.Helper()
	return newEnv(t, func(deps *transport.Deps) {
		deps.Returns.Service = appreturns.NewService(store, store, shop, fake.NewLimiter(), nil)
	})
}

func seedFulfillmentReturn(t *testing.T, store *fake.Store, purchaseID, buyer ids.UUID) (string, ids.UUID) {
	t.Helper()
	id := ids.UUIDFromSHA256(string(purchaseID))
	group := checkout.Group{
		TenantID:           "t1",
		ExternalCheckoutID: string(purchaseID) + ":t1",
		OrderID:            "o1",
	}
	purchase := checkout.Restore(checkout.State{
		ID:      purchaseID,
		BuyerID: buyer,
		Groups:  []checkout.Group{group},
	})
	snapshot := returns.Snapshot{
		Address: returns.Address{
			TenantID:           group.TenantID,
			ExternalCheckoutID: group.ExternalCheckoutID,
			GroupID:            "t1",
			ID:                 id,
		},
		Revision:         1,
		ShippingPayer:    "store",
		PickupPoint:      &returns.PickupPoint{ID: "pv1", Address: "Канонический адрес", Carrier: "cdek"},
		ShipmentCreation: &returns.ShipmentCreation{State: "registered"},
		Shipment: &returns.Shipment{
			Number:   "N1",
			Status:   "created",
			Handover: &returns.Handover{Code: "C1"},
		},
	}
	if err := store.Do(context.Background(), func(ctx context.Context, tx ports.Tx) error {
		if err := tx.Checkouts().Add(ctx, purchase); err != nil {
			return err
		}
		return tx.Returns().Apply(ctx, purchaseID, snapshot)
	}); err != nil {
		t.Fatal(err)
	}
	return "/api/v1/checkout/" + string(purchaseID) + "/returns", id
}
