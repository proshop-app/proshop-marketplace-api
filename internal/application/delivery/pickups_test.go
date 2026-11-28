package delivery_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	app "github.com/proshop-app/proshop-marketplace/internal/application/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/platformguard"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// waitingContext сигнализирует, когда вызов уже вошёл в ожидание общей загрузки.
type waitingContext struct {
	context.Context
	waiting chan struct{}
	once    sync.Once
}

type pickupCacheFailure struct {
	raw       []byte
	readErr   error
	writeErr  error
	readCalls int
	writes    []time.Duration
}

func (c *pickupCacheFailure) Get(context.Context, string) ([]byte, bool, error) {
	c.readCalls++
	return c.raw, c.raw != nil, c.readErr
}

func (c *pickupCacheFailure) Set(_ context.Context, _ string, _ []byte, ttl time.Duration) error {
	c.writes = append(c.writes, ttl)
	return c.writeErr
}

func (c *waitingContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.waiting) })
	return c.Context.Done()
}

func setup(t *testing.T, attempts int) (*app.Service, *fake.Platform, *fake.Store) {
	t.Helper()
	store := fake.NewStore()
	platform := fake.NewPlatform()
	// Обратный порядок создания не должен менять порядок опроса.
	for _, tenant := range []ids.TenantID{"t2", "t1"} {
		store.SeedTenant(participant.TenantState{TenantID: tenant, Status: participant.TenantActive})
		store.SeedParticipant(participant.State{
			TenantID: tenant,
			Stage:    participant.StageConnected,
			Enabled:  true,

			Delivery: participant.DeliverySettings{Regions: []string{"RU-AD"}, Carriers: []string{"cdek", "yandex"}},
		})
	}
	service := app.NewService(store, guarded(platform, 20*time.Millisecond), fake.NewPickupCache(), app.Config{
		Attempts:     attempts,
		TTL:          time.Hour,
		QuoteTimeout: 20 * time.Millisecond,
	})
	return service, platform, store
}

// guarded повторяет сборку процесса: срок вызова магазина ставит только ограждение.
func guarded(platform *fake.Platform, timeout time.Duration) *platformguard.Client {
	return platformguard.New(
		platform,
		platformguard.Config{
			StrictTimeout:         timeout,
			MaxConcurrent:         128,
			CheckoutMaxConcurrent: 64,
			ReadMaxConcurrent:     64,
			TenantMaxConcurrent:   8,
			QueueSize:             1024,
			TenantQueueSize:       32,
			TenantStateSize:       10000,
			TenantIdleTTL:         10 * time.Minute,
			FailureThreshold:      5,
			FailureWindow:         30 * time.Second,
			FailureMinCalls:       20,
			FailurePercent:        50,
			OpenInterval:          5 * time.Second,
		},
		fake.NewClock(time.Now()),
		nil,
		nil,
	)
}

func answer() ports.PickupPoints {
	return ports.PickupPoints{
		Available: true,
		Items: []delivery.PickupPoint{
			{Carrier: "cdek", Code: "p1", City: "Город", RegionCode: "RU-AD", Address: "Адрес"},
		},
	}
}

func TestFailedCleanupIsObservable(t *testing.T) {
	read := errors.New("отказ чтения Redis")
	write := errors.New("отказ записи Redis")
	for _, tc := range []struct {
		name        string
		cache       pickupCacheFailure
		sellerFails bool
		wantLog     string
	}{
		{name: "промах"},
		{name: "запись истекла", cache: pickupCacheFailure{raw: []byte(`{"expiresAt":"2000-01-01T00:00:00Z"}`)}},
		{name: "Redis недоступен", cache: pickupCacheFailure{readErr: read}, wantLog: read.Error()},
		{
			name:    "запись повреждена",
			cache:   pickupCacheFailure{raw: []byte("{")},
			wantLog: "unexpected end of JSON input",
		},
		{name: "не записан каталог", cache: pickupCacheFailure{writeErr: write}, wantLog: write.Error()},
		{
			name:        "не записан отказ магазина",
			cache:       pickupCacheFailure{writeErr: write},
			sellerFails: true,
			wantLog:     write.Error(),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertPickupCacheFallback(t, &tc.cache, tc.sellerFails, tc.wantLog)
		})
	}
}

func assertPickupCacheFallback(t *testing.T, cache *pickupCacheFailure, sellerFails bool, wantLog string) {
	t.Helper()
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	_, platform, store := setup(t, 1)
	platform.SetPickupPoints("t1", answer())
	ttl := time.Hour
	if sellerFails {
		platform.Fail("t1", errors.New("магазин недоступен"))
		ttl = 5 * time.Second
	}
	service := app.NewService(store, platform, cache, app.Config{
		Attempts:     1,
		TTL:          time.Hour,
		QuoteTimeout: time.Second,
	})
	for range 2 {
		points, err := service.Search(context.Background(), "cdek", "Город")
		if sellerFails {
			if !errors.Is(err, app.ErrSellerUnreachable) {
				t.Fatalf("ошибка магазина: %v", err)
			}
		} else if err != nil || len(points) != 1 {
			t.Fatalf("каталог магазина: %v, ошибка: %v", points, err)
		}
	}
	if cache.readCalls != 1 || len(cache.writes) != 1 || cache.writes[0] != ttl || len(platform.PickupCalls()) != 1 {
		t.Fatalf("чтений: %d, записи: %v, магазины: %v", cache.readCalls, cache.writes, platform.PickupCalls())
	}
	if wantLog == "" && log.Len() != 0 || wantLog != "" && strings.Count(log.String(), wantLog) != 1 {
		t.Fatalf("журнал кэша: %s", &log)
	}
}

func TestFallbackAndCache(t *testing.T) {
	for _, unavailable := range []bool{false, true} {
		t.Run(map[bool]string{false: "служба не подключена", true: "нет ответа"}[unavailable], func(t *testing.T) {
			service, platform, _ := setup(t, 3)
			if unavailable {
				platform.Fail("t1", errors.New("нет связи"))
			}
			platform.SetPickupPoints("t2", answer())
			for _, city := range []string{"Город", "  ГОРОД  "} {
				points, err := service.Search(context.Background(), "cdek", city)
				if err != nil || len(points) != 1 {
					t.Fatal(points, err)
				}
			}
			calls := platform.PickupCalls()
			if len(calls) != 2 || calls[0].Tenant != "t1" || calls[1].Tenant != "t2" {
				t.Fatal(calls)
			}
			if _, err := service.Search(context.Background(), "cdek", "Другой город"); err != nil {
				t.Fatal(err)
			}
			if len(platform.PickupCalls()) != 3 {
				t.Fatal(platform.PickupCalls())
			}
		})
	}
}

func TestUnavailableLimitAndEmpty(t *testing.T) {
	service, platform, _ := setup(t, 1)
	platform.Fail("t1", errors.New("нет связи"))
	platform.SetPickupPoints("t2", answer())
	if _, err := service.Search(context.Background(), "cdek", "Город"); !errors.Is(err, app.ErrSellerUnreachable) {
		t.Fatal(err)
	}
	if len(platform.PickupCalls()) != 1 {
		t.Fatal(platform.PickupCalls())
	}
	service, platform, _ = setup(t, 3)
	platform.Fail("t1", errors.New("нет связи"))
	platform.Fail("t2", errors.New("нет связи"))
	for i := 0; i < 2; i++ {
		if _, err := service.Search(context.Background(), "cdek", "Город"); !errors.Is(err, app.ErrSellerUnreachable) {
			t.Fatal(err)
		}
	}
	if len(platform.PickupCalls()) != 2 {
		t.Fatal("отказ должен кэшироваться кратко")
	}
	service, platform, _ = setup(t, 3)
	platform.SetPickupPoints("t1", ports.PickupPoints{Available: true})
	points, err := service.Search(context.Background(), "yandex", "Город")
	if err != nil || len(points) != 0 || len(platform.PickupCalls()) != 1 {
		t.Fatal(points, err)
	}
}

func TestEmptyCatalogueIsCachedBriefly(t *testing.T) {
	for _, available := range []bool{false, true} {
		service, platform, _ := setup(t, 3)
		if available {
			platform.SetPickupPoints("t1", ports.PickupPoints{Available: true})
		}
		for i := 0; i < 2; i++ {
			points, err := service.Search(context.Background(), "cdek", "Город")
			if err != nil || len(points) != 0 {
				t.Fatal(points, err)
			}
		}
		expected := 2
		if available {
			expected = 1
		}
		if len(platform.PickupCalls()) != expected {
			t.Fatal(platform.PickupCalls())
		}
	}
}

func TestConcurrentMissAndDeadline(t *testing.T) {
	service, platform, _ := setup(t, 3)
	platform.SetPickupPoints("t2", answer())
	platform.BeforePickup = func(ctx context.Context, tenant ids.TenantID) error {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("нет дедлайна магазина")
		}
		if tenant == "t1" {
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			points, err := service.Search(context.Background(), "cdek", "Город")
			if err != nil || len(points) != 1 {
				t.Error(points, err)
			}
		}()
	}
	wg.Wait()
	if len(platform.PickupCalls()) != 2 {
		t.Fatal(platform.PickupCalls())
	}
}

func TestLeaderCancellationDoesNotCancelSharedLoad(t *testing.T) {
	_, platform, store := setup(t, 3)
	service := app.NewService(store, platform, fake.NewPickupCache(), app.Config{
		Attempts:     3,
		TTL:          time.Hour,
		QuoteTimeout: time.Second,
	})
	platform.SetPickupPoints("t1", answer())
	started := make(chan struct{})
	release := make(chan struct{})
	platform.BeforePickup = func(ctx context.Context, _ ids.TenantID) error {
		close(started)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	leader, cancelLeader := context.WithCancel(context.Background())
	defer cancelLeader()
	leaderResult := make(chan error, 1)
	go func() {
		_, err := service.Search(leader, "cdek", "Город")
		leaderResult <- err
	}()
	<-started
	timeout, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	waiter := &waitingContext{Context: timeout, waiting: make(chan struct{})}
	waiterResult := make(chan error, 1)
	go func() {
		points, err := service.Search(waiter, "cdek", "Город")
		if err == nil && (len(points) != 1 || points[0].Code != "p1") {
			err = errors.New("ожидающий не получил пункт")
		}
		waiterResult <- err
	}()
	<-waiter.waiting
	cancelLeader()
	select {
	case err := <-leaderResult:
		if !errors.Is(err, context.Canceled) {
			t.Error("ведущий не получил свою отмену", err)
		}
	case <-timeout.Done():
		t.Error("ведущий продолжает ждать магазин после отмены")
	}
	close(release)
	if err := <-waiterResult; err != nil {
		t.Fatal("отмена ведущего затронула ожидающего", err)
	}
	if len(platform.PickupCalls()) != 1 {
		t.Fatal("ожидающий создал отдельную загрузку", platform.PickupCalls())
	}
}

func TestSharedPickupLoadCompletesAfterLastClientLeaves(t *testing.T) {
	_, platform, store := setup(t, 3)
	service := app.NewService(store, platform, fake.NewPickupCache(), app.Config{
		Attempts:     3,
		TTL:          time.Hour,
		QuoteTimeout: time.Second,
	})
	platform.SetPickupPoints("t1", answer())
	started, stopped := make(chan struct{}), make(chan struct{})
	platform.BeforePickup = func(ctx context.Context, _ ids.TenantID) error {
		close(started)
		<-stopped
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := service.Search(ctx, "cdek", "Город")
		done <- err
	}()
	<-started
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	close(stopped)
	points, err := service.Search(context.Background(), "cdek", "Город")
	if err != nil || len(points) != 1 || len(platform.PickupCalls()) != 1 {
		t.Fatal("общая загрузка не сохранилась", points, platform.PickupCalls(), err)
	}
}
