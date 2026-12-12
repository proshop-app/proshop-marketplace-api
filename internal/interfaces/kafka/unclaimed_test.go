package kafka_test

import (
	"context"
	"strings"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/kafka"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

const confirmedUnclaimed = `{"version":1,"tenantId":"t1","externalCheckoutId":"` + orderCheckoutID + `:t1",
    "groupId":"t1","orderId":"o1","outboundShipmentId":"s1","carrier":"cdek",
    "returnedToSenderAt":"2026-12-10T10:00:00Z","confirmedBy":"staff-1","confirmedAt":"2026-12-10T11:00:00Z"}`

type unclaimedRecorder struct {
	fact moneyrefund.Fact
	id   string
}

func (r *unclaimedRecorder) ApplyFact(_ context.Context, id string, fact moneyrefund.Fact) error {
	r.fact, r.id = fact, id
	return nil
}

func TestUnclaimedEventRequiresSellerConfirmation(t *testing.T) {
	ctx := context.Background()
	target := &unclaimedRecorder{}
	router := kafka.NewRouter(&recorder{}, &recorder{}).WithUnclaimedReturns(target)
	event := kafka.Envelope{
		Topic:   kafka.TopicUnclaimedReturned,
		EventID: "unclaimed:0:1",
		Message: message("t1:o1", confirmedUnclaimed),
	}
	if err := router.Handle(ctx, event); err != nil {
		t.Fatal(err)
	}
	fact := target.fact
	if fact.Kind != moneyrefund.Unclaimed || fact.BasisID != "o1" || fact.ConfirmedBy != "staff-1" ||
		fact.ConfirmedAt == nil || target.id != event.EventID || string(fact.PurchaseID) != orderCheckoutID {
		t.Fatalf("подтверждённый невыкуп: %+v", fact)
	}
	for _, invalid := range []string{
		strings.Replace(confirmedUnclaimed, `"confirmedBy":"staff-1"`, `"evidenceRef":"unused"`, 1),
		strings.Replace(confirmedUnclaimed, `"confirmedAt":"2026-12-10T11:00:00Z"`, `"confirmedAt":null`, 1),
		strings.Replace(confirmedUnclaimed, `"groupId":"t1"`, `"groupId":"t2"`, 1),
		strings.Replace(confirmedUnclaimed, `"orderId":"o1"`, `"orderId":"o2"`, 1),
	} {
		event.Message = message("t1:o1", invalid)
		if err := router.Handle(ctx, event); errs.CodeOf(err) != errs.Invalid {
			t.Fatalf("ожидалась ошибка договора: %v", err)
		}
	}
}

func TestReceiptRefundMarkerDecodedSeparately(t *testing.T) {
	target := &returnRecorder{}
	router := kafka.NewRouter(&recorder{}, &recorder{}).WithReturns(target)
	body := strings.TrimSuffix(returnSnapshot, "}") + `,
        "receipt":{"moneyRefundBasisVersion":1,"acceptedAt":"2026-12-18T10:00:00Z","items":[]}}`
	event := kafka.Envelope{
		Topic:   kafka.TopicReturnChanged,
		EventID: "returns:0:11",
		Message: message("t1:"+returnID, body),
	}
	if err := router.Handle(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if len(target.events) != 1 || target.events[0].MoneyRefundBasisVersion != 1 ||
		target.events[0].Snapshot.Receipt == nil || target.events[0].Snapshot.Receipt.AcceptedAt.IsZero() {
		t.Fatal("маркер и публичная приёмка должны разбираться раздельно")
	}
}
