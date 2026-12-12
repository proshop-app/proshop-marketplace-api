package jobs

import (
	"context"
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

// MoneyRefundMetrics считает внешние вызовы возврата и журналирует классы ошибок.
type MoneyRefundMetrics struct {
	logger *slog.Logger
	calls  *prometheus.CounterVec
}

// NewMoneyRefundMetrics регистрирует счётчик по каналу и исходу внешнего вызова.
func NewMoneyRefundMetrics(logger *slog.Logger, registerer prometheus.Registerer) *MoneyRefundMetrics {
	calls := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "marketplace_money_refund_calls_total",
			Help: "Вызовы кассы и доставки проекции денежного возврата по исходу.",
		},
		[]string{"operation", "outcome"},
	)
	registerer.MustRegister(calls)
	return &MoneyRefundMetrics{logger: logger, calls: calls}
}

// RecordRefundCall считает вызов и пишет адресную диагностику отказа.
func (m *MoneyRefundMetrics) RecordRefundCall(ctx context.Context, call ports.RefundCall) {
	m.calls.WithLabelValues(call.Channel, call.Outcome).Inc()
	if call.ErrorClass == "" {
		return
	}
	m.logger.WarnContext(
		ctx,
		"денежный возврат: ошибка внешнего вызова",
		slog.String("tenantId", string(call.TenantID)),
		slog.String("refundId", string(call.RefundID)),
		slog.Int("attempt", call.Attempt),
		slog.String("channel", call.Channel),
		slog.String("outcome", call.Outcome),
		slog.String("errorClass", call.ErrorClass),
	)
}
