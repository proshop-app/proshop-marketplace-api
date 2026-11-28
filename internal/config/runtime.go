package config

import (
	"net/url"
	"time"
)

// HTTP — сервер REST.
type HTTP struct {
	RequestTimeout         time.Duration
	ReferenceImportTimeout time.Duration
	Addr                   string
	ShutdownTimeout        time.Duration
	// TrustedProxies — сколько прокси перед сервисом дописывают X-Forwarded-For. От него
	// зависит адрес клиента, а с ним лимиты по адресу: больше, чем прокси на деле, — и
	// клиент снова подставляет адрес сам.
	TrustedProxies int
}

// Search — общий движок каталога площадки.
type Search struct {
	CandidatesToken     string
	MaintenanceInterval time.Duration
	URL                 string
	Token               string
}

// Outbox — разбор очереди задач.
type Outbox struct {
	RetryMetricsInterval time.Duration
	MaxAttempts          int
	Batch                int
	PerTenant            int
	Lease                time.Duration
}

// Retention — сроки хранения служебных записей.
type Retention struct {
	ProcessedEvents    time.Duration
	PurchaseQuarantine time.Duration
	ParkedEvents       time.Duration
	Challenges         time.Duration
	Interval           time.Duration
}

// Settings — сверка настроек магазинов с сервером.
type Settings struct {
	StoreCardRefreshDelay time.Duration
	SyncInterval          time.Duration
}

func (r *reader) http() HTTP {
	return HTTP{
		RequestTimeout:         r.duration("HTTP_REQUEST_TIMEOUT", 25*time.Second),
		ReferenceImportTimeout: r.duration("HTTP_REFERENCE_IMPORT_TIMEOUT", 120*time.Second),
		Addr:                   r.str("HTTP_ADDR", ":8080"),
		ShutdownTimeout:        r.duration("SHUTDOWN_TIMEOUT", 20*time.Second),
		TrustedProxies:         r.nonNegative("HTTP_TRUST_PROXY", 0),
	}
}

func (r *reader) search() Search {
	return Search{
		CandidatesToken:     r.str("SEARCH_CANDIDATES_TOKEN", ""),
		MaintenanceInterval: r.duration("SEARCH_MAINTENANCE_INTERVAL", time.Minute),
		URL:                 r.httpURL("SEARCH_URL"),
		Token:               r.required("SEARCH_MARKETPLACE_TOKEN"),
	}
}

func (r *reader) outbox() Outbox {
	return Outbox{
		RetryMetricsInterval: r.duration("OUTBOX_RETRY_METRICS_INTERVAL", time.Minute),
		MaxAttempts:          r.positive("OUTBOX_MAX_ATTEMPTS", 10),
		Batch:                r.positive("OUTBOX_BATCH", 200),
		PerTenant:            r.positive("OUTBOX_PER_TENANT", 200),
		Lease:                r.duration("OUTBOX_LEASE", 90*time.Second),
	}
}

func (r *reader) retention() Retention {
	return Retention{
		ProcessedEvents:    r.duration("RETENTION_PROCESSED_EVENTS", 14*24*time.Hour),
		PurchaseQuarantine: r.duration("RETENTION_SEARCH_PURCHASE_QUARANTINE", 3*24*time.Hour),
		ParkedEvents:       r.duration("RETENTION_PARKED_EVENTS", 30*24*time.Hour),
		Challenges:         r.duration("RETENTION_CHALLENGES", 24*time.Hour),
		Interval:           r.duration("RETENTION_INTERVAL", time.Hour),
	}
}

func (r *reader) settings() Settings {
	return Settings{
		SyncInterval:          r.duration("SETTINGS_SYNC_INTERVAL", 5*time.Minute),
		StoreCardRefreshDelay: r.duration("STORE_CARD_REFRESH_DELAY", 30*time.Second),
	}
}

func (r *reader) httpURL(name string) string {
	raw := r.required(name)
	if raw != "" {
		parsed, err := url.Parse(raw)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			r.fail(name, "ожидается адрес http(s)://хост")
		}
	}

	return raw
}
