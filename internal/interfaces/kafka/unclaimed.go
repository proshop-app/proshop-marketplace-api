package kafka

import (
	"context"
	"strings"
	"time"

	kafkago "github.com/segmentio/kafka-go"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// UnclaimedReturns принимает подтверждённый магазином факт полного невыкупа.
type UnclaimedReturns interface {
	ApplyFact(context.Context, string, moneyrefund.Fact) error
}

type unclaimedEvent struct {
	Version            int          `json:"version"`
	TenantID           ids.TenantID `json:"tenantId"`
	ExternalCheckoutID string       `json:"externalCheckoutId"`
	GroupID            string       `json:"groupId"`
	OrderID            string       `json:"orderId"`
	OutboundShipmentID string       `json:"outboundShipmentId"`
	ReturnedToSenderAt time.Time    `json:"returnedToSenderAt"`
	ConfirmedBy        string       `json:"confirmedBy"`
	ConfirmedAt        time.Time    `json:"confirmedAt"`
	Carrier            string       `json:"carrier"`
}

// WithUnclaimedReturns добавляет к маршрутизатору топик подтверждения невыкупа.
func (r *Router) WithUnclaimedReturns(target UnclaimedReturns) *Router {
	r.handlers[TopicUnclaimedReturned] = bind(target, unclaimedReturned)
	return r
}

func unclaimedReturned(ctx context.Context, target UnclaimedReturns, envelope Envelope) error {
	var event unclaimedEvent
	if err := decode(envelope.Message, &event); err != nil {
		return err
	}
	key := unclaimedKey(envelope.Message)
	if key.kind != orderOrder || key.entity != event.OrderID || !event.valid(key.tenant) {
		return ErrInvalidPayload.WithMessage("событие подтверждения невыкупа вне договора")
	}
	if _, err := resolveTenant(key.tenant, string(event.TenantID), tenantHeader(envelope.Message)); err != nil {
		return err
	}
	purchase, err := orderCheckout(event.ExternalCheckoutID, event.TenantID)
	if err != nil {
		return err
	}
	confirmed := event.ConfirmedAt.UTC()
	return target.ApplyFact(ctx, envelope.EventID, moneyrefund.Fact{
		Address: moneyrefund.Address{
			PurchaseID:         purchase,
			TenantID:           event.TenantID,
			GroupID:            event.GroupID,
			OrderID:            event.OrderID,
			ExternalCheckoutID: event.ExternalCheckoutID,
		},
		Kind:               moneyrefund.Unclaimed,
		BasisID:            event.OrderID,
		At:                 event.ReturnedToSenderAt.UTC(),
		ConfirmedBy:        event.ConfirmedBy,
		ConfirmedAt:        &confirmed,
		OutboundShipmentID: event.OutboundShipmentID,
		Carrier:            event.Carrier,
	})
}

func (e unclaimedEvent) valid(tenant string) bool {
	return e.Version == 1 && e.TenantID != "" && e.GroupID == tenant &&
		boundedUnclaimedField(e.ConfirmedBy) && boundedUnclaimedField(e.OrderID) &&
		boundedUnclaimedField(e.OutboundShipmentID) && boundedUnclaimedField(e.Carrier) &&
		!e.ReturnedToSenderAt.IsZero() && !e.ConfirmedAt.Before(e.ReturnedToSenderAt)
}

func boundedUnclaimedField(value string) bool {
	return len(value) <= 128 && strings.TrimSpace(value) != ""
}

func unclaimedKey(message kafkago.Message) orderingKey {
	raw := string(message.Key)
	i := strings.LastIndexByte(raw, ':')
	if i < 0 || !boundedUnclaimedField(raw[i+1:]) {
		return orderingKey{}
	}
	tenant, err := ids.ParseTenantID(raw[:i])
	if err != nil {
		return orderingKey{}
	}
	return orderingKey{kind: orderOrder, tenant: string(tenant), entity: raw[i+1:]}
}
