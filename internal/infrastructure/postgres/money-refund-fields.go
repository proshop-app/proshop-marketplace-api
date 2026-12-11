package postgres

import (
	"encoding/json"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

const (
	// Покупательские проекции собираются в существующей выборке из тех же колонок,
	// которые ограничивают выплату. Отсутствующая операция или сводка остаётся NULL.
	buyerRefundView = `CASE WHEN mr.id IS NOT NULL THEN jsonb_build_object(
		'id', mr.id, 'state', mr.state, 'currency', 'RUB', 'updatedAt', mr.updated_at,
		'mode', CASE WHEN mr.amount IS NOT NULL THEN 'test' ELSE '' END,
		'amountMinor', mr.amount, 'goodsMinor', mr.goods, 'outboundMinor', mr.outbound,
		'succeededAt', mr.succeeded_at,
		'reasonCode', CASE
			WHEN mr.failure_code = 'PAYMENT_UNAVAILABLE' THEN 'PAYMENT_UNAVAILABLE'
			WHEN mr.state = 'failed' THEN 'PROVIDER_DECLINED'
			WHEN mr.stage = 'reconciling' THEN 'REVIEW_REQUIRED'
			ELSE '' END
	) END`
	refundSummaryView = `CASE WHEN s.summary_at IS NOT NULL THEN jsonb_build_object(
		'currency', 'RUB', 'mode', CASE WHEN s.confirmed THEN 'test' ELSE '' END,
		'pendingCount', s.pending_count, 'pendingKnownMinor', s.pending_known,
		'pendingUnknownCount', s.pending_unknown_count, 'succeededMinor', s.succeeded,
		'failedCount', s.failed_count, 'failedKnownMinor', s.failed_known,
		'failedUnknownCount', s.failed_unknown_count, 'notRequiredCount', s.not_required_count,
		'updatedAt', s.summary_at
	) END`
	refundShareFields = `s.purchase_id, s.tenant_id, s.order_id, s.external_checkout_id,
		s.paid_lines, s.amount, s.outbound, s.confirmed, s.version, s.blocked, s.kind, s.accepted,
		s.assigned, s.reserved, s.succeeded, ` + refundSummaryView
	refundOperationFields = `coalesce(mr.id::text, ''), coalesce(mr.state, ''), coalesce(mr.stage, ''),
		mr.version, mr.updated_at, coalesce(mr.failure_code, ''), coalesce(mr.receipt_status, ''),
		mr.succeeded_at, coalesce(mr.delivery, ''), mr.purchase_id, mr.tenant_id, mr.order_id, mr.kind, mr.basis_id,
		mr.amount, mr.goods, mr.outbound`
	refundOperationDetails = `mr.digest, mr.created_at, mr.next_check_at, mr.attempt_no,
		mr.external_checkout_id, mr.fact_at, mr.accepted_items, mr.confirmed_by,
		mr.confirmed_at, mr.outbound_shipment_id, mr.carrier, mr.event_id, mr.source_revision,
		mr.calculation_version, mr.ranges, coalesce(mr.projection_error, '')`
	refundAttemptFields = `a.attempt_no, a.attempt_key, a.request_digest, a.provider_id,
		a.state, a.started_at, a.checked_at, a.request, a.result`
)

type refundAmounts struct {
	amount   *int64
	goods    *int64
	outbound *int64
}

type refundOperationRow struct {
	value                   moneyrefund.Operation
	amounts                 refundAmounts
	purchase, tenant, order *string
	kind, basis             *string
	version                 *int64
	updatedAt               *time.Time
}

type refundDetailRow struct {
	refundOperationRow
	digest, external, actor, shipment, carrier, event *string
	createdAt, factAt                                 *time.Time
	attempt, calculationVersion                       *int
	sourceRevision                                    *int64
	items, ranges                                     []byte
}

type refundShareRow struct {
	value                                moneyrefund.Share
	payment                              moneyrefund.Payment
	external                             *string
	lines, accepted, summary             []byte
	amount, outbound, assigned, reserved int64
	succeeded                            int64
}

type refundAttemptRow struct {
	value                          moneyrefund.Attempt
	number                         *int
	key, digest, providerID, state *string
	startedAt                      *time.Time
	request, result                []byte
}

func (r *refundShareRow) targets() []any {
	s, p := &r.value, &r.payment
	return []any{
		&p.PurchaseID,
		&p.TenantID,
		&p.OrderID,
		&r.external,
		&r.lines,
		&r.amount,
		&r.outbound,
		&s.Confirmed,
		&s.Version,
		&s.Blocked,
		&s.Kind,
		&r.accepted,
		&r.assigned,
		&r.reserved,
		&r.succeeded,
		&r.summary,
	}
}

func (r *refundShareRow) decode() (moneyrefund.Share, error) {
	s, p := r.value, r.payment
	s.Assigned, s.Reserved, s.Succeeded = money.FromKopecks(r.assigned), money.FromKopecks(r.reserved),
		money.FromKopecks(r.succeeded)
	if err := decodeOptionalJSON(r.accepted, &s.Accepted); err != nil {
		return s, err
	}
	if err := decodeOptionalJSON(r.summary, &s.Summary); err != nil {
		return s, err
	}
	if r.external != nil {
		p.GroupID, p.ExternalCheckoutID = string(p.TenantID), *r.external
		p.Amount, p.Outbound = money.FromKopecks(r.amount), money.FromKopecks(r.outbound)
		if err := json.Unmarshal(r.lines, &p.Lines); err != nil {
			return s, err
		}
		s.Payment = &p
	}
	return s, nil
}

func (r *refundOperationRow) targets() []any {
	o := &r.value
	return []any{
		&o.ID,
		&o.State,
		&o.Stage,
		&r.version,
		&r.updatedAt,
		&o.Failure,
		&o.ReceiptStatus,
		&o.SucceededAt,
		&o.Delivery,
		&r.purchase,
		&r.tenant,
		&r.order,
		&r.kind,
		&r.basis,
		&r.amounts.amount,
		&r.amounts.goods,
		&r.amounts.outbound,
	}
}

func (r *refundOperationRow) decode() moneyrefund.Operation {
	o := r.value
	if o.ID == "" {
		return o
	}
	o.Version, o.UpdatedAt = *r.version, *r.updatedAt
	o.MarkSaved()
	o.Fact.PurchaseID, o.Fact.TenantID = ids.UUID(*r.purchase), ids.TenantID(*r.tenant)
	o.Fact.GroupID, o.Fact.OrderID, o.Fact.Kind, o.Fact.BasisID = *r.tenant, *r.order, *r.kind, *r.basis
	if r.amounts.amount != nil {
		o.Calculation = &moneyrefund.Calculation{
			Amount:   money.FromKopecks(*r.amounts.amount),
			Goods:    money.FromKopecks(*r.amounts.goods),
			Outbound: money.FromKopecks(*r.amounts.outbound),
		}
	}
	return o
}

func (r *refundDetailRow) targets() []any {
	return append(
		r.refundOperationRow.targets(),
		&r.digest,
		&r.createdAt,
		&r.value.NextCheckAt,
		&r.attempt,
		&r.external,
		&r.factAt,
		&r.items,
		&r.actor,
		&r.value.Fact.ConfirmedAt,
		&r.shipment,
		&r.carrier,
		&r.event,
		&r.sourceRevision,
		&r.calculationVersion,
		&r.ranges,
		&r.value.DeliveryError,
	)
}

func (r *refundDetailRow) decode() (moneyrefund.Operation, error) {
	o := r.refundOperationRow.decode()
	if o.ID == "" {
		return o, nil
	}
	o.Digest, o.CreatedAt, o.Attempt = *r.digest, *r.createdAt, *r.attempt
	o.Fact.ExternalCheckoutID, o.Fact.At, o.Fact.ConfirmedBy = *r.external, *r.factAt, *r.actor
	o.Fact.OutboundShipmentID, o.Fact.Carrier = *r.shipment, *r.carrier
	o.Source.EventID, o.Source.Revision = *r.event, *r.sourceRevision
	if err := decodeOptionalJSON(r.items, &o.Fact.Items); err != nil {
		return o, err
	}
	if o.Calculation != nil {
		o.Calculation.Version = *r.calculationVersion
		return o, decodeOptionalJSON(r.ranges, &o.Calculation.Ranges)
	}
	return o, nil
}

func (r *refundAttemptRow) targets() []any {
	return []any{
		&r.number,
		&r.key,
		&r.digest,
		&r.providerID,
		&r.state,
		&r.startedAt,
		&r.value.CheckedAt,
		&r.request,
		&r.result,
	}
}

func (r *refundAttemptRow) decode() (moneyrefund.Attempt, error) {
	a := r.value
	if r.number == nil {
		return a, nil
	}
	a.Number, a.Key, a.Digest, a.ProviderID = *r.number, *r.key, *r.digest, refundString(r.providerID)
	a.State, a.StartedAt = *r.state, *r.startedAt
	if err := json.Unmarshal(r.request, &a.Request); err != nil {
		return a, err
	}
	return a, json.Unmarshal(r.result, &a.Result)
}
