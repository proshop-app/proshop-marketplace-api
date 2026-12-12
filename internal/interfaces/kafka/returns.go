package kafka

import (
	"context"
	"strings"

	kafkago "github.com/segmentio/kafka-go"

	appreturns "github.com/proshop-app/proshop-marketplace/internal/application/returns"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const returnEventVersion = 1

// Returns применяет снимок заявки магазина.
type Returns interface {
	ApplyEvent(context.Context, appreturns.Event) error
}

type returnEvent struct {
	Version int `json:"version"`
	Receipt *struct {
		returns.Receipt
		MoneyRefundBasisVersion *int `json:"moneyRefundBasisVersion"`
	} `json:"receipt,omitempty"`
	returns.Snapshot
}

// WithReturns подключает разбор событий заявок к маршрутизатору.
func (r *Router) WithReturns(target Returns) *Router {
	r.handlers[TopicReturnChanged] = bind(target, returnChanged)
	return r
}

func returnChanged(ctx context.Context, target Returns, envelope Envelope) error {
	var event returnEvent
	if err := decode(envelope.Message, &event); err != nil {
		return err
	}
	key := returnKey(envelope.Message)
	if key.kind != orderReturn || key.entity != string(event.ID) {
		return ErrInvalidPayload.WithMessage("ключ события возврата не соответствует заявке")
	}
	if _, err := resolveTenant(key.tenant, string(event.TenantID), tenantHeader(envelope.Message)); err != nil {
		return err
	}
	if event.Version != returnEventVersion || event.TenantID == "" || event.GroupID != key.tenant ||
		!event.Valid() {
		return ErrInvalidPayload.WithMessage("снимок возврата вне договора")
	}
	purchase, err := orderCheckout(event.ExternalCheckoutID, event.TenantID)
	if err != nil {
		return err
	}
	var marker int
	if event.Receipt != nil {
		event.Snapshot.Receipt = &event.Receipt.Receipt
		if version := event.Receipt.MoneyRefundBasisVersion; version != nil {
			if *version != returnEventVersion {
				return ErrInvalidPayload.WithMessage("неизвестный маркер денежной приёмки")
			}
			marker = *version
		}
	}
	return target.ApplyEvent(ctx, appreturns.Event{
		MoneyRefundBasisVersion: marker,
		EventID:                 envelope.EventID,
		PurchaseID:              purchase,
		Snapshot:                event.Snapshot,
	})
}

func returnKey(message kafkago.Message) orderingKey {
	key := string(message.Key)
	split := strings.LastIndexByte(key, ':')
	if split < 0 {
		return orderingKey{}
	}
	tenant, entity := key[:split], key[split+1:]
	_, tenantErr := ids.ParseTenantID(tenant)
	_, entityErr := ids.ParseUUID(entity)
	if tenantErr != nil || entityErr != nil {
		return orderingKey{}
	}
	return orderingKey{kind: orderReturn, tenant: tenant, entity: entity}
}
