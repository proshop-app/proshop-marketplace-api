package jobs

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

func TestMoneyRefundMetricsAggregateTenantsAndLogFailure(t *testing.T) {
	var log bytes.Buffer
	registry := prometheus.NewRegistry()
	metrics := NewMoneyRefundMetrics(slog.New(slog.NewTextHandler(&log, nil)), registry)
	call := ports.RefundCall{
		TenantID:   "t1",
		RefundID:   "refund-1",
		Attempt:    2,
		Channel:    ports.RefundCallCash,
		Outcome:    ports.RefundCallConflict,
		ErrorClass: "conflict",
	}
	ctx := context.Background()
	metrics.RecordRefundCall(ctx, call)
	call.TenantID, call.RefundID = "t2", "refund-2"
	metrics.RecordRefundCall(ctx, call)

	line := log.String()
	if !strings.Contains(line, "tenantId=t1 refundId=refund-1 attempt=2") ||
		!strings.Contains(line, "outcome=conflict errorClass=conflict") {
		t.Fatalf("нет полей диагностики отказа кассы: %s", line)
	}

	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	if len(families) != 1 || families[0].GetName() != "marketplace_money_refund_calls_total" ||
		len(families[0].Metric) != 1 {
		t.Fatalf("метрика должна объединять магазины: %v", families)
	}
	metric := families[0].Metric[0]
	if metric.GetCounter().GetValue() != 2 || len(metric.Label) != 2 ||
		metric.Label[0].GetName() != "operation" || metric.Label[0].GetValue() != ports.RefundCallCash ||
		metric.Label[1].GetName() != "outcome" || metric.Label[1].GetValue() != ports.RefundCallConflict {
		t.Fatalf("неожиданные метки и значение счётчика: %v", metric)
	}
}
