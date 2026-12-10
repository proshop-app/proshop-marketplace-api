package main

import (
	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/application/platformguard"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/platformapi"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/telemetry"
)

type guardedPlatform interface {
	ports.PlatformAPI
	ports.SellerReturns
	ports.PlatformServerGate
}

func (s *server) buildPlatform(now ports.Clock) (ports.CitySuggestions, guardedPlatform) {
	cfg := s.cfg
	upstream := platformapi.New(platformapi.Config{
		BaseURL: cfg.Platform.URL,
		Token:   cfg.Platform.Token,
		Timeout: cfg.Platform.Timeout,
		Conns:   cfg.Platform.MaxConcurrent,
	})
	platform := platformguard.New(
		upstream,
		platformguard.Config{
			ReadTimeout:           cfg.Platform.ReadTimeout,
			StrictTimeout:         cfg.Platform.Timeout,
			CacheTTL:              cfg.Platform.CacheTTL,
			StaleTTL:              cfg.Platform.StaleTTL,
			CacheSize:             cfg.Platform.CacheSize,
			MaxConcurrent:         cfg.Platform.MaxConcurrent,
			TenantMaxConcurrent:   cfg.Platform.TenantMaxConcurrent,
			CheckoutMaxConcurrent: cfg.Platform.CheckoutMaxConcurrent,
			ReadMaxConcurrent:     cfg.Platform.ReadMaxConcurrent,
			QueueSize:             cfg.Platform.QueueSize,
			TenantQueueSize:       cfg.Platform.TenantQueueSize,
			TenantStateSize:       cfg.Platform.TenantStateSize,
			TenantIdleTTL:         cfg.Platform.TenantIdleTTL,
			FailureThreshold:      cfg.Platform.FailureThreshold,
			FailureWindow:         cfg.Platform.FailureWindow,
			FailureMinCalls:       cfg.Platform.FailureMinCalls,
			FailurePercent:        cfg.Platform.FailurePercent,
			OpenInterval:          cfg.Platform.OpenInterval,
			LogInterval:           cfg.Platform.LogInterval,
		},
		now,
		telemetry.NewPlatform(s.metrics),
		s.logger,
	)
	platform.SetServerChanged(func() {
		s.wake.NotifyLocal(ports.WorkHints{appcheckout.TaskCreateOrder: {}})
	})
	return upstream, platform.WithReturns(upstream)
}
