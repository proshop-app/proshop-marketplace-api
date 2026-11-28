// Package delivery получает пункты выдачи через магазины.
package delivery

import (
	"container/list"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/identity"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Бюджет сериализованных справочников, без обрезания большого города: он остаётся один.
const (
	pickupCacheMemoryBytes = 64 * 1024 * 1024
	// Четыре загрузки по 20 с не занимают места оформления; очередь ограничивает фон при переборе городов.
	pickupLoadLimit         = 4
	pickupCheckoutLoadLimit = 4
	pickupCleanupBatch      = 256
	pickupCleanupInterval   = time.Second
	pickupQueueLimit        = 32
	pickupNegativeTTL       = 30 * time.Second
	pickupFailureTTL        = 5 * time.Second
)

// ErrSellerUnreachable — источник не ответил, успешного справочника нет.
var ErrSellerUnreachable = errs.New(errs.Unavailable, "seller_unreachable", "магазины не ответили")

// Config ограничивает нагрузку и время ожидания магазинов.
type Config struct {
	Attempts     int
	TTL          time.Duration
	QuoteTimeout time.Duration
}

// Service объединяет одновременные промахи одного ключа в пределах процесса.
type Service struct {
	uow             ports.UnitOfWork
	platform        ports.PlatformAPI
	cache           ports.PickupCache
	config          Config
	mu              sync.Mutex
	flights         map[string]*flight
	selectionOwners map[ids.UUID]*flight
	catalogs        map[string]*list.Element
	lru             list.List
	cleanupCursor   *list.Element
	nextCleanup     time.Time
	checkoutLoads   chan struct{}
	cacheBytes      int
	loads           chan struct{}
	sourceMu        sync.Mutex
	sources         map[delivery.Carrier]ids.TenantID
	cacheReads      singleflight.Group
}

type pickupCatalog struct {
	Points    []delivery.PickupPoint `json:"points"`
	Failed    bool                   `json:"failed,omitempty"`
	ExpiresAt time.Time              `json:"expiresAt"`
	index     *delivery.PickupIndex
	bytes     int
}

type pickupCacheEntry struct {
	key     string
	catalog *pickupCatalog
}

// NewService собирает поиск пунктов и общий кэш.
func NewService(uow ports.UnitOfWork, platform ports.PlatformAPI, cache ports.PickupCache, cfg Config) *Service {
	return &Service{
		uow:             uow,
		platform:        platform,
		cache:           cache,
		config:          cfg,
		flights:         make(map[string]*flight),
		selectionOwners: make(map[ids.UUID]*flight),
		catalogs:        make(map[string]*list.Element),
		loads:           make(chan struct{}, pickupLoadLimit),
		checkoutLoads:   make(chan struct{}, pickupCheckoutLoadLimit),
		sources:         make(map[delivery.Carrier]ids.TenantID),
	}
}

// Carriers — службы, поддерживаемые контрактом настроек магазинов.
func (s *Service) Carriers() []delivery.CarrierInfo {
	return delivery.Carriers()
}

// Search возвращает первый успешный список; отказ службы позволяет перейти к следующему магазину.
func (s *Service) Search(ctx context.Context, carrier delivery.Carrier, city string) ([]delivery.PickupPoint, error) {
	catalog, err := s.catalogue(ctx, carrier, city, "")
	if err != nil {
		return nil, err
	}
	return slices.Clone(catalog.Points), nil
}

func (s *Service) catalogue(
	ctx context.Context,
	carrier delivery.Carrier,
	city string,
	buyerID ids.UUID,
) (*pickupCatalog, error) {
	if !slices.ContainsFunc(s.Carriers(), func(item delivery.CarrierInfo) bool { return item.Code == carrier }) {
		return nil, delivery.ErrInvalidCarrier
	}
	city, err := delivery.NormalizeCity(city)
	if err != nil {
		return nil, err
	}
	class := ports.PlatformCatalog
	if buyerID != "" {
		class = ports.PlatformCheckout
	}
	ctx = ports.WithPlatformCallClass(ctx, class)
	key := "v5:" + string(carrier) + ":" + strings.ToLower(city)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cached := s.memoryCatalog(key); cached != nil {
		return cached, catalogueError(cached)
	}
	// Redis читается до допуска фоновой загрузки: холодный шторм не закрывает тёплый каталог другой реплики.
	if cached := s.sharedCacheRead(ctx, key); cached != nil {
		return cached, catalogueError(cached)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.awaitCatalog(ctx, key, carrier, city, buyerID)
}

func (s *Service) fetchCatalog(
	ctx context.Context,
	key string,
	carrier delivery.Carrier,
	city string,
) (*pickupCatalog, error) {
	candidates, err := s.candidates(ctx, carrier)
	if err != nil {
		return nil, err
	}
	points, err := s.fetch(ctx, carrier, city, candidates)
	if err != nil {
		return nil, err
	}
	ttl := s.config.TTL
	if len(points) == 0 {
		ttl = pickupNegativeTTL
	}
	catalog := &pickupCatalog{Points: points, ExpiresAt: time.Now().Add(ttl)}
	s.storeCatalog(ctx, key, catalog, ttl)
	return catalog, nil
}

// QueryFor фильтрует по уже построенной сетке, не декодируя Redis и не копируя город.
func (s *Service) QueryFor(
	ctx context.Context,
	carrier delivery.Carrier,
	city string,
	regions []string,
	box *delivery.Bounds,
	offset, limit int,
) (delivery.PickupArea, error) {
	catalog, err := s.catalogue(ctx, carrier, city, "")
	if err != nil {
		return delivery.PickupArea{}, err
	}
	if regions == nil {
		regions = catalog.index.Regions()
	}
	if len(catalog.Points) > 0 && !catalog.index.SupportsRegions(regions) {
		return delivery.PickupArea{}, delivery.ErrRegionNotAllowed
	}
	if box != nil {
		return catalog.index.Area(*box, regions), nil
	}
	return catalog.index.List(regions, offset, limit), nil
}

func (s *Service) candidates(ctx context.Context, carrier delivery.Carrier) ([]ids.TenantID, error) {
	// База не вызывается под замком: медленная карта не задерживает проверку выбранного ПВЗ.
	s.sourceMu.Lock()
	after := s.sources[carrier]
	s.sourceMu.Unlock()
	tenants, err := s.readSources(ctx, carrier, after)
	if err == nil && len(tenants) > 0 {
		s.sourceMu.Lock()
		// Запоздавший ответ не откатывает уже продвинутый курсор.
		if s.sources[carrier] == after {
			s.sources[carrier] = tenants[0]
		}
		s.sourceMu.Unlock()
	}
	return tenants, err
}

// readSources выбирает источник перед вызовом, не удерживая устаревшую пачку после ожидания другого магазина.
func (s *Service) readSources(
	ctx context.Context,
	carrier delivery.Carrier,
	after ids.TenantID,
) ([]ids.TenantID, error) {
	var tenants []ids.TenantID
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		var err error
		tenants, err = tx.Participants().PickupSources(ctx, string(carrier), after, 1)
		if err != nil || len(tenants) > 0 || after == "" {
			return err
		}
		tenants, err = tx.Participants().PickupSources(ctx, string(carrier), "", 1)
		return err
	})
	return tenants, err
}

func (s *Service) fetch(
	ctx context.Context,
	carrier delivery.Carrier,
	city string,
	tenants []ids.TenantID,
) ([]delivery.PickupPoint, error) {
	failed := 0
	seen := make(map[ids.TenantID]bool)
	for attempted := 0; attempted < s.config.Attempts && len(tenants) > 0; attempted++ {
		tenant := tenants[0]
		if seen[tenant] {
			break
		}
		seen[tenant] = true
		// Бюджет — данными: срок вызову ставит только ограждение платформы.
		callCtx := ports.WithPlatformCallBudget(ctx, ports.PickupCatalogBudget(s.config.QuoteTimeout))
		if ports.PlatformClassFromContext(ctx) != ports.PlatformCheckout {
			callCtx = ports.WithPlatformCallClass(callCtx, ports.PlatformCatalog)
		}
		answer, err := s.platform.PickupPoints(callCtx, tenant, carrier, city)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err == nil && answer.Available {
			return answer.Items, nil
		}
		if err != nil {
			failed++
		}
		if attempted+1 < s.config.Attempts {
			tenants, err = s.readSources(ctx, carrier, tenant)
			if err != nil {
				return nil, err
			}
		}
	}
	if failed > 0 {
		return nil, ErrSellerUnreachable
	}
	return []delivery.PickupPoint{}, nil
}

// Point проверяет код по списку выбранной службы в городе.
func (s *Service) Point(
	ctx context.Context,
	buyerID ids.UUID,
	carrier delivery.Carrier,
	code, city string,
) (delivery.PickupPoint, error) {
	if buyerID == "" {
		return delivery.PickupPoint{}, identity.ErrUnauthorized
	}
	return s.lookupPoint(ctx, carrier, code, city, buyerID)
}

// ProfilePoint использует общий пул карты: профиль не занимает резерв выбора ПВЗ покупки.
func (s *Service) ProfilePoint(
	ctx context.Context,
	carrier delivery.Carrier,
	code, city string,
) (delivery.PickupPoint, error) {
	return s.lookupPoint(ctx, carrier, code, city, "")
}

func (s *Service) lookupPoint(
	ctx context.Context,
	carrier delivery.Carrier,
	code, city string,
	buyerID ids.UUID,
) (delivery.PickupPoint, error) {
	catalog, err := s.catalogue(ctx, carrier, city, buyerID)
	if err != nil {
		return delivery.PickupPoint{}, err
	}
	for _, point := range catalog.Points {
		if point.Code == code && point.Carrier == carrier {
			return point, nil
		}
	}
	return delivery.PickupPoint{}, delivery.ErrPickupPointNotFound
}

func catalogueError(catalog *pickupCatalog) error {
	if catalog.Failed {
		return ErrSellerUnreachable
	}
	return nil
}
