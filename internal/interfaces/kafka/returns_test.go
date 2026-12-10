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
    "checkoutId":"` + orderCheckoutID + `:t1","orderId":"o1","items":[{"itemId":"p1","quantity":1}],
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
	if decoded.EventID != event.EventID || string(decoded.PurchaseID) != orderCheckoutID ||
		decoded.Snapshot.Revision != 1 || decoded.Snapshot.Items[0].ItemID != "p1" {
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
