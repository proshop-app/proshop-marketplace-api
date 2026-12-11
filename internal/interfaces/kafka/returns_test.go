package kafka_test

import (
	"context"
	"strings"
	"testing"

	appreturns "github.com/proshop-app/proshop-marketplace/internal/application/returns"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/kafka"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

const returnID = "00000000-0000-4000-8000-000000000001"

const returnSnapshot = `{"version":1,"tenantId":"t1","id":"` + returnID + `","groupId":"t1",
    "checkoutId":"` + orderCheckoutID + `:t1","orderId":"o1","orderNumber":"10122026-0001",
    "items":[{"itemId":"p1","name":"Рубашка","variantLabel":"Синяя, M","quantity":1},
             {"itemId":"p2","name":"Ремень","quantity":2}],
    "reason":"defect","status":"submitted","revision":1,"requestedAt":"2026-12-10T10:00:00Z",
    "deadlineAt":"2026-12-20T10:00:00Z","shippingPayer":"store"}`

type returnRecorder struct {
	events []appreturns.Event
}

func (r *returnRecorder) ApplyEvent(_ context.Context, event appreturns.Event) error {
	r.events = append(r.events, event)
	return nil
}

func TestMarketplaceReturnEvent(t *testing.T) {
	target := &returnRecorder{}
	router := kafka.NewRouter(&recorder{}, &recorder{}).WithReturns(target)
	ctx := context.Background()
	event := kafka.Envelope{
		Topic:   kafka.TopicReturnChanged,
		EventID: "return:0:1",
		Message: message("t1:"+returnID, returnSnapshot),
	}
	if err := router.Handle(ctx, event); err != nil {
		t.Fatal(err)
	}
	decoded := target.events[0]
	items := decoded.Snapshot.Items
	if decoded.EventID != event.EventID || string(decoded.PurchaseID) != orderCheckoutID ||
		decoded.Snapshot.Revision != 1 || decoded.Snapshot.OrderNumber != "10122026-0001" ||
		len(items) != 2 || items[0].ItemID != "p1" || items[0].Name != "Рубашка" ||
		items[0].VariantLabel != "Синяя, M" || items[1].Name != "Ремень" || items[1].VariantLabel != "" {
		t.Fatalf("снимок возврата: %+v", decoded)
	}

	for _, invalid := range []string{
		strings.Replace(returnSnapshot, `"groupId":"t1"`, `"groupId":"t2"`, 1),
		strings.Replace(returnSnapshot, `"version":1`, `"version":2`, 1),
		strings.Replace(returnSnapshot, `"tenantId":"t1"`, `"tenantId":"t2"`, 1),
	} {
		event.Message = message("t1:"+returnID, invalid)
		if err := router.Handle(ctx, event); errs.CodeOf(err) != errs.Invalid {
			t.Fatalf("ожидалась ошибка договора: %v", err)
		}
	}
	if len(target.events) != 1 {
		t.Fatalf("обработано событий: %d", len(target.events))
	}
}

func TestMarketplaceReturnFulfillmentEvent(t *testing.T) {
	target := &returnRecorder{}
	router := kafka.NewRouter(&recorder{}, &recorder{}).WithReturns(target)
	payload := strings.TrimSuffix(returnSnapshot, "}") + `,
		"pickupPoint":{"id":"pv1","address":"Подтверждённый адрес","carrier":"cdek"},
		"shipmentCreation":{"state":"registered"},
		"shipment":{"id":"s1","carrier":"cdek","number":"N1","trackingUrl":"https://tracking.example/N1"`
	created := payload + `,"status":"created","statusChangedAt":"2026-12-11T10:00:00Z",
			"handover":{"number":"N1","code":"C1","pickupPoint":{"id":"pv2","address":"Точка сдачи"},
				"shipByAt":"2026-12-17T10:00:00Z","instructions":"Назовите код"}}}`
	event := kafka.Envelope{
		Topic:   kafka.TopicReturnChanged,
		EventID: "return:0:2",
		Message: message("t1:"+returnID, created),
	}
	if err := router.Handle(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	snapshot := target.events[0].Snapshot
	if snapshot.ShippingPayer != "store" || snapshot.PickupPoint.Carrier != "cdek" ||
		snapshot.PickupPoint.Address != "Подтверждённый адрес" || snapshot.ShipmentCreation.State != "registered" {
		t.Fatalf("состояние оформления: %+v", snapshot)
	}
	shipment := snapshot.Shipment
	if shipment.Carrier != "cdek" || shipment.Status != "created" || shipment.StatusChangedAt.IsZero() ||
		shipment.Number != "N1" || shipment.TrackingURL == "" || shipment.Handover.Code != "C1" ||
		shipment.Handover.ShipByAt == nil || shipment.Handover.PickupPoint.ID != "pv2" {
		t.Fatalf("отправление: %+v", shipment)
	}
	delivered := strings.Replace(payload, `"revision":1`, `"revision":2`, 1) +
		`,"status":"delivered","statusChangedAt":"2026-12-18T10:00:00Z"},
		"receipt":{"acceptedAt":"2026-12-18T10:00:00Z","items":[
			{"itemId":"p2","quantity":2,"acceptedQuantity":0,"differenceQuantity":2}]},
		"completedAt":"2026-12-18T10:00:00Z"}`
	event.Message = message("t1:"+returnID, delivered)
	if err := router.Handle(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	completed := target.events[1].Snapshot
	receipt := completed.Receipt
	if completed.Shipment.Handover != nil || completed.Shipment.Number != "N1" || receipt.AcceptedAt.IsZero() ||
		completed.CompletedAt == nil || len(receipt.Items) != 1 ||
		receipt.Items[0].AcceptedQuantity != 0 || receipt.Items[0].DifferenceQuantity != 2 {
		t.Fatalf("итог приёмки: %+v", receipt)
	}
}
