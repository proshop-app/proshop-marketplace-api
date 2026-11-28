package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
)

type metricLease struct {
	err      error
	attempts int
	cancel   context.CancelFunc
}

type leasedStats struct {
	reads int
	now   time.Time
}

type leasedMetricCase struct {
	name          string
	gauge         string
	busyValue     float64
	busyPresent   bool
	failureMetric string
	newPass       func(metricFixture) func(context.Context)
}

type metricFixture struct {
	t        *testing.T
	stats    *leasedStats
	logger   *slog.Logger
	registry *prometheus.Registry
	lease    *metricLease
}

type indexPass func(context.Context) (bool, error)

func (s *metricLease) Run(ctx context.Context, pass func(context.Context) error) error {
	s.attempts++
	if s.attempts >= 2 && s.cancel != nil {
		s.cancel()
		return ctx.Err()
	}
	if s.err != nil {
		return s.err
	}
	return pass(ctx)
}

func (s *leasedStats) Stats(context.Context) ([]appreference.Stats, error) {
	s.reads++
	return []appreference.Stats{{Dictionary: "d1", Revision: 7}}, nil
}

func (s *leasedStats) Report(context.Context, bool) (ports.ModelKeyReport, error) {
	s.reads++
	return ports.ModelKeyReport{Counts: []ports.ModelKeyCount{{Schema: "s1", Source: "identity", Offers: 7}}}, nil
}

func (s *leasedStats) OpenStats(context.Context) ([]moderation.OpenStat, error) {
	s.reads++
	return []moderation.OpenStat{{TenantID: "t1", Count: 7, Oldest: s.now}}, nil
}

func (s *leasedStats) ReadyLanes(context.Context) ([]ports.ReadyLane, error) {
	s.reads++
	return []ports.ReadyLane{{Kind: "k1", Tenants: 7, Oldest: s.now}}, nil
}

func (s *leasedStats) RetryStats(context.Context) ([]ports.TaskRetryStats, error) {
	s.reads++
	return []ports.TaskRetryStats{{Kind: "k1", Count: 7, Oldest: s.now}}, nil
}

func (p indexPass) Maintain(ctx context.Context) (bool, error) {
	return p(ctx)
}

func TestLeasedStatsKeepTheirOwnMetricPolicy(t *testing.T) {
	cases := []leasedMetricCase{
		{
			name:        "reference",
			gauge:       "marketplace_reference_revision",
			busyValue:   7,
			busyPresent: true,
			newPass: func(f metricFixture) func(context.Context) {
				return NewReferenceStatsRunner(f.stats, time.Hour, f.logger, f.registry).WithSchedule(f.lease).RunOnce
			},
		},
		{
			name:        "model-keys",
			gauge:       "marketplace_model_key_offers_by_schema",
			busyValue:   7,
			busyPresent: true,
			newPass: func(f metricFixture) func(context.Context) {
				return NewModelKeyStatsRunner(f.stats, f.logger, f.registry).WithSchedule(f.lease).RunOnce
			},
		},
		{
			name:  "moderation",
			gauge: "marketplace_moderation_cases_open",
			newPass: func(f metricFixture) func(context.Context) {
				m := NewModerationMetrics(f.registry)
				return f.singlePass(func(ctx context.Context) error {
					return m.Run(ctx, f.stats, time.Nanosecond, f.logger, f.lease)
				})
			},
		},
		{
			name:          "outbox-ready",
			gauge:         "marketplace_outbox_ready_tenants",
			failureMetric: "marketplace_outbox_ready_errors_total",
			newPass: func(f metricFixture) func(context.Context) {
				return NewOutboxReadyRunner(f.stats, f.lease, f.logger, f.registry).RunOnce
			},
		},
		{
			name:          "outbox-retries",
			gauge:         "marketplace_outbox_retry_tasks",
			failureMetric: "marketplace_outbox_retry_stats_failures_total",
			newPass: func(f metricFixture) func(context.Context) {
				runner := NewOutboxRetryStatsRunner(
					f.stats,
					fake.NewClock(f.stats.now),
					time.Nanosecond,
					f.logger,
					f.registry,
				)
				return f.singlePass(runner.WithSchedule(f.lease).Run)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			checkLeasedStats(t, tc)
		})
	}
}

func (f metricFixture) singlePass(run func(context.Context) error) func(context.Context) {
	return func(ctx context.Context) {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		f.t.Helper()
		f.lease.cancel = cancel
		if err := run(ctx); err != nil {
			f.t.Fatal(err)
		}
	}
}

func checkLeasedStats(t *testing.T, tc leasedMetricCase) {
	t.Helper()
	var journal strings.Builder
	logger := slog.New(slog.NewTextHandler(&journal, nil))
	registry := prometheus.NewRegistry()
	stats := &leasedStats{now: time.Now().Add(-time.Minute)}
	lease := &metricLease{}
	pass := tc.newPass(metricFixture{
		t:        t,
		stats:    stats,
		logger:   logger,
		registry: registry,
		lease:    lease,
	})
	ctx := context.Background()

	pass(ctx)
	assertLeaseMetric(t, registry, tc.gauge, 7, true)

	lease.attempts = 0
	lease.err = errors.New("причина сбоя аренды")
	pass(ctx)
	assertLeaseMetric(t, registry, tc.gauge, 7, true)
	if !strings.Contains(journal.String(), lease.err.Error()) {
		t.Fatal(journal.String())
	}
	if tc.failureMetric != "" {
		assertLeaseMetric(t, registry, tc.failureMetric, 1, true)
	}

	lease.attempts = 0
	lease.err = fmt.Errorf("обёрнутый отказ: %w", ports.ErrIntervalTaken)
	journal.Reset()
	pass(ctx)
	assertLeaseMetric(t, registry, tc.gauge, tc.busyValue, tc.busyPresent)
	if tc.name == "moderation" {
		assertLeaseMetric(t, registry, "marketplace_moderation_case_oldest_age_seconds", 0, true)
	}
	if stats.reads != 1 || journal.Len() != 0 {
		t.Fatal(stats.reads, journal.String())
	}
	if tc.failureMetric != "" {
		assertLeaseMetric(t, registry, tc.failureMetric, 1, true)
	}
}

func assertLeaseMetric(t *testing.T, registry *prometheus.Registry, name string, want float64, present bool) {
	t.Helper()
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, family := range families {
		if family.GetName() == name {
			metric := family.GetMetric()[0]
			got := metric.GetGauge().GetValue() + metric.GetCounter().GetValue()
			if !present || got != want {
				t.Fatalf("%s: получено %v, ожидалось %v, присутствие %t", name, got, want, present)
			}
			return
		}
	}
	if present {
		t.Fatal("нет метрики", name)
	}
}

func TestLeasedIndexBusyAndFailureHaveDifferentRetryPolicy(t *testing.T) {
	ctx := context.Background()
	registry := prometheus.NewRegistry()
	lease := &metricLease{err: ports.ErrIntervalTaken}
	reads := 0
	var fail error
	maintainer := indexPass(func(context.Context) (bool, error) {
		reads++
		return false, fail
	})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	runner := NewIndexMaintenanceRunner(maintainer, time.Second, logger, registry).WithSchedule(lease, nil)
	if runner.check(ctx) || reads != 0 {
		t.Fatal("занятый интервал не должен выполнять или планировать проход")
	}
	lease.err, fail = nil, ports.ErrRebuildBusy
	if runner.check(ctx) || reads != 1 {
		t.Fatal("занятая пересборка не должна планировать проход")
	}
	fail = errors.New("поиск недоступен")
	if !runner.check(ctx) || reads != 2 {
		t.Fatal("отказ требует повторного прохода")
	}
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, metric := range families[0].GetMetric() {
		got[metric.GetLabel()[0].GetValue()] = metric.GetCounter().GetValue()
	}
	if got["busy"] != 2 || got["failed"] != 1 {
		t.Fatal(got)
	}
}
