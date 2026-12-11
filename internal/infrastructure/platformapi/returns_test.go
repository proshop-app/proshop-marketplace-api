package platformapi_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/platformapi"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

const (
	returnPath = "/api/v1/internal/marketplace-returns/tenants/t1/checkouts/" +
		"00000000-0000-4000-8000-000000000002:t1/groups/t1/returns"
	returnBuyer ids.UUID = "00000000-0000-4000-8000-000000000003"
	photoPrefix          = "image-prefix"
	photoTail            = "-rest"
)

var returnAddress = returns.Address{
	ID:                 "00000000-0000-4000-8000-000000000001",
	TenantID:           "t1",
	GroupID:            "t1",
	ExternalCheckoutID: "00000000-0000-4000-8000-000000000002:t1",
}

func TestCreateMarketplaceReturnContract(t *testing.T) {
	routes := map[string][2]string{
		"POST " + returnPath: {"return-create.json", "return-created.json"},
	}
	client := server(t, routes, http.StatusCreated)
	input := ports.CreateReturn{
		ID:      returnAddress.ID,
		BuyerID: returnBuyer,
		Items:   []returns.Item{{ItemID: "p1", Quantity: 1}},
		Reason:  "defect",
		Details: returns.Details{
			PickupPoint: &returns.PickupPoint{ID: "pv1", Address: "Адрес", Carrier: "cdek"},
		},
	}
	record, err := client.CreateReturn(context.Background(), returnAddress, input)
	if err != nil || record.ID != returnAddress.ID || record.Revision != 1 ||
		record.PickupPoint == nil || *record.PickupPoint != *input.PickupPoint {
		t.Fatalf("карточка созданной заявки: %+v %v", record, err)
	}
	assertReturnOrderSnapshot(t, record)
}

func TestReadMarketplaceReturnDisputeContract(t *testing.T) {
	path := returnPath + "/" + string(returnAddress.ID)
	routes := map[string][2]string{
		"GET " + path: {"", "return-dispute.json"},
	}
	client := server(t, routes, http.StatusOK)
	card, err := client.ReturnDispute(context.Background(), returnAddress, "op@example.test")
	if err != nil || card.Dispute == nil || card.Dispute.Status != "resolved" || len(card.Journal) != 2 {
		t.Fatalf("карточка спора: %+v %v", card, err)
	}
	assertReturnOrderSnapshot(t, card.Record)
	if card.PickupPoint == nil || card.PickupPoint.Address != "Адрес" || card.PickupPoint.Carrier != "" {
		t.Fatalf("ожидался сохранённый ПВЗ без перевозчика: %+v", card.PickupPoint)
	}
	if card.ShipmentCreation.State != "registered" || card.Shipment.Status != "delivered" ||
		card.Receipt.Items[0].Comment != "Позиция отсутствует" || card.Receipt.Items[0].AcceptedQuantity != 0 {
		t.Fatalf("оформление и приёмка для оператора: %+v", card)
	}
}

func assertReturnOrderSnapshot(t *testing.T, record returns.Record) {
	t.Helper()
	if record.OrderNumber != "10122026-0001" || len(record.Items) != 1 ||
		record.Items[0].Name != "Рубашка" || record.Items[0].VariantLabel != "Синяя, M" {
		t.Fatalf("снимок заказа: %+v", record.Snapshot)
	}
}

func TestUploadMarketplaceReturnPhotoStreamsWithLength(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	seen := make(chan struct{})
	response := fixture(t, "return-uploaded.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertPhotoStream(t, r, seen)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(response)
	}))
	defer srv.Close()
	client := platformapi.New(platformapi.Config{BaseURL: srv.URL, Token: "service-token", Timeout: 5 * time.Second})
	reader, writer := io.Pipe()
	defer func() { _ = reader.Close() }()
	safego.Go("return-photo-fixture", func() {
		defer func() { _ = writer.Close() }()
		if _, err := io.WriteString(writer, photoPrefix); err != nil {
			return
		}
		select {
		case <-seen:
			_, _ = io.WriteString(writer, photoTail)
		case <-ctx.Done():
		}
	})
	photo, err := client.UploadReturnPhoto(ctx, returnAddress, returnBuyer, ports.ReturnUpload{
		Body:        reader,
		Size:        int64(len(photoPrefix) + len(photoTail)),
		ContentType: "image/webp",
	})
	if err != nil || photo.ID == "" {
		t.Fatalf("потоковое фото: %+v %v", photo, err)
	}
}

func TestMarketplaceReturnPhotoLinksContract(t *testing.T) {
	path := returnPath + "/" + string(returnAddress.ID) + "/photos"
	requests := make(chan string, 2)
	response := fixture(t, "return-photo-links.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != path ||
			r.Header.Get(platformapi.HeaderToken) != "service-token" {
			t.Errorf("запрос к магазину: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- r.URL.RawQuery
		_, _ = w.Write(response)
	}))
	defer srv.Close()
	client := platformapi.New(platformapi.Config{BaseURL: srv.URL, Token: "service-token", Timeout: time.Second})
	ctx := context.Background()
	photos, err := client.BuyerReturnPhotoLinks(ctx, returnAddress, returnBuyer)
	assertPhotoLinks(t, photos, err)
	photos, err = client.ReturnPhotoLinks(ctx, returnAddress, "op@example.test")
	assertPhotoLinks(t, photos, err)
	if len(requests) != 2 || <-requests != "buyerId="+string(returnBuyer) ||
		<-requests != "operatorId=op%40example.test" {
		t.Fatal("магазин должен получить ровно один параметр с подтверждённым ID на каждый запрос")
	}
}

func assertPhotoLinks(t *testing.T, photos []ports.ReturnPhotoLink, err error) {
	t.Helper()
	if err != nil || len(photos) != 1 || photos[0].PhotoID != "00000000-0000-4000-8000-000000000004" ||
		photos[0].URL != "https://bucket.example/signed-photo" ||
		!photos[0].ExpiresAt.Equal(time.Date(2026, 12, 10, 10, 5, 0, 0, time.UTC)) {
		t.Fatalf("ссылки от магазина: %+v %v", photos, err)
	}
}

func assertPhotoStream(t *testing.T, r *http.Request, seen chan struct{}) {
	t.Helper()
	path := returnPath + "/" + string(returnAddress.ID) + "/uploads"
	if r.URL.Path != path || r.URL.Query().Get("buyerId") != string(returnBuyer) ||
		r.ContentLength != int64(len(photoPrefix)+len(photoTail)) ||
		r.Header.Get(platformapi.HeaderToken) != "service-token" || r.Header.Get("Content-Type") != "image/webp" {
		t.Error("магазин не получил параметры потоковой загрузки")
	}
	prefix := make([]byte, len(photoPrefix))
	if _, err := io.ReadFull(r.Body, prefix); err != nil || string(prefix) != photoPrefix {
		t.Errorf("начало потока: %q %v", prefix, err)
	}
	close(seen)
	var tail strings.Builder
	if _, err := io.Copy(&tail, r.Body); err != nil || tail.String() != photoTail {
		t.Errorf("конец потока: %q %v", tail.String(), err)
	}
}

func TestMarketplaceReturnCarriersContract(t *testing.T) {
	for _, tc := range []struct {
		name string
		file string
		want []delivery.Carrier
	}{
		{name: "Список", file: "return-carriers.json", want: []delivery.Carrier{"cdek"}},
		{name: "Пустой список", file: "return-carriers-empty.json", want: []delivery.Carrier{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := fixture(t, tc.file)
			client := returnReadFixture(t, "/carriers", func(w http.ResponseWriter, r *http.Request) {
				if r.URL.RawQuery != "buyerId="+string(returnBuyer) {
					t.Errorf("параметры запроса магазина: %s", r.URL.RawQuery)
				}
				_, _ = w.Write(body)
			})
			got, err := client.ReturnCarriers(context.Background(), returnAddress, returnBuyer)
			if err != nil || got == nil || !slices.Equal(got, tc.want) {
				t.Fatalf("перевозчики: %v, ошибка: %v", got, err)
			}
		})
	}
}

func TestMarketplaceReturnCarriersRejectsInvalidResponse(t *testing.T) {
	for _, data := range []string{`["cdek","unknown"]`, `null`} {
		client := returnReadFixture(t, "/carriers", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"ok":true,"status":200,"data":`+data+`}`)
		})
		got, err := client.ReturnCarriers(context.Background(), returnAddress, returnBuyer)
		if got != nil || !errors.Is(err, platformapi.ErrInvalidResponse) {
			t.Fatalf("некорректные перевозчики %s: %v, ошибка: %v", data, got, err)
		}
	}
}

func TestMarketplaceReturnPickupPointsContract(t *testing.T) {
	requests := make(chan url.Values, 2)
	client := returnReadFixture(t, "/pickup-points", func(w http.ResponseWriter, r *http.Request) {
		requests <- r.URL.Query()
		_, _ = io.WriteString(w, `{"ok":true,"status":200,"data":{"items":[],"nextCursor":"next_1"}}`)
	})
	query := ports.ReturnPickupQuery{
		Carrier: "cdek",
		City:    "Город",
		Search:  "ул. & дом",
		Limit:   50,
		Cursor:  "cursor-1",
	}
	page, err := client.ReturnPickupPoints(context.Background(), returnAddress, returnBuyer, query)
	if err != nil || page.Items == nil || len(page.Items) != 0 || page.NextCursor != "next_1" {
		t.Fatalf("пустая промежуточная страница: %+v %v", page, err)
	}
	if len(requests) != 1 {
		t.Fatalf("вызовов магазина: %d", len(requests))
	}
	got := <-requests
	if len(got) != 6 || got.Get("buyerId") != string(returnBuyer) || got.Get("carrier") != query.Carrier ||
		got.Get("city") != query.City || got.Get("q") != query.Search || got.Get("cursor") != query.Cursor ||
		got.Get("limit") != "50" {
		t.Fatalf("параметры продавцу: %v", got)
	}
}

func TestMarketplaceReturnPickupPointsRefusals(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
		want   error
	}{
		{status: 400, code: "REQUEST_QUERY_INVALID", want: returns.ErrInput},
		{status: 404, code: "RETURN_NOT_FOUND", want: returns.ErrNotFound},
		{status: 409, code: "RETURN_ORDER_NOT_RECEIVED", want: returns.ErrNotReceived},
		{status: 422, code: "RETURN_SHIPMENT_ROUTE_UNSUPPORTED", want: returns.ErrRouteUnsupported},
		{status: 422, code: "RETURN_SHIPMENT_CARRIER_UNAVAILABLE", want: returns.ErrCarrierUnavailable},
		{status: 502, code: "RETURN_PICKUP_POINTS_FAILED", want: returns.ErrUnavailable},
	} {
		t.Run(tc.code, func(t *testing.T) {
			client := returnReadFixture(t, "/pickup-points", func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, `{"ok":false,"code":"`+tc.code+`"}`)
			})
			query := ports.ReturnPickupQuery{Carrier: "cdek", City: "Город", Limit: 20}
			_, err := client.ReturnPickupPoints(context.Background(), returnAddress, returnBuyer, query)
			if !errors.Is(err, tc.want) {
				t.Fatalf("отказ магазина: %v, ожидалось %v", err, tc.want)
			}
			var gateway *ports.PlatformServerFailure
			if errors.As(err, &gateway) {
				t.Fatalf("ответ магазина записан в отказ общего шлюза: %v", err)
			}
		})
	}
}

func returnReadFixture(t *testing.T, suffix string, answer http.HandlerFunc) *platformapi.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != returnPath+suffix ||
			r.Header.Get(platformapi.HeaderToken) != "service-token" {
			t.Errorf("запрос к магазину: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		answer(w, r)
	}))
	t.Cleanup(srv.Close)
	return platformapi.New(platformapi.Config{BaseURL: srv.URL, Token: "service-token", Timeout: time.Second})
}
