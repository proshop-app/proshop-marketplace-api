package delivery

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

type flight struct {
	owners  []ids.UUID
	cancel  context.CancelFunc
	done    chan struct{}
	catalog *pickupCatalog
	err     error
}

func (s *Service) awaitCatalog(
	ctx context.Context,
	key string,
	carrier delivery.Carrier,
	city string,
	buyerID ids.UUID,
) (*pickupCatalog, error) {
	pool := s.loads
	flightKey := key
	if buyerID != "" {
		pool = s.checkoutLoads
		flightKey = "checkout:" + key
	}
	s.mu.Lock()
	// Пока читался Redis, прежняя загрузка могла завершиться и убрать свой flight.
	if cached := s.catalogAt(key, time.Now()); cached != nil {
		s.mu.Unlock()
		return cached, catalogueError(cached)
	}
	f, ok := s.flights[flightKey]
	// Лимит закреплён за загрузкой: уход HTTP-запроса не открывает покупателю следующий холодный город.
	if buyerID != "" {
		if active := s.selectionOwners[buyerID]; active != nil && active != f {
			s.mu.Unlock()
			return nil, delivery.ErrSelectionBusy
		}
	}
	if !ok {
		queued := 0
		for running := range s.flights {
			if strings.HasPrefix(running, "checkout:") == (pool == s.checkoutLoads) {
				queued++
			}
		}
		if queued >= cap(pool)+pickupQueueLimit {
			s.mu.Unlock()
			return nil, ErrSellerUnreachable
		}
		// Общая загрузка завершается в своём бюджете, даже если карта уже сменила область.
		budget := time.Duration(s.config.Attempts)*s.config.QuoteTimeout + 5*time.Second
		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), budget)
		f = &flight{done: make(chan struct{}), cancel: cancel}
		s.flights[flightKey] = f
		safego.Run(
			"delivery.pickup-load",
			func() error {
				var err error
				f.catalog, err = s.load(loadCtx, key, carrier, city, pool)
				return err
			},
			func(err error) {
				s.finishLoad(loadCtx, key, flightKey, f, err)
			},
		)
	}
	if buyerID != "" && s.selectionOwners[buyerID] == nil {
		s.selectionOwners[buyerID] = f
		f.owners = append(f.owners, buyerID)
	}
	s.mu.Unlock()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-f.done:
		return f.catalog, f.err
	}
}

// load занимает место пула загрузок и собирает каталог города с индексом.
func (s *Service) load(
	ctx context.Context,
	key string,
	carrier delivery.Carrier,
	city string,
	pool chan struct{},
) (*pickupCatalog, error) {
	select {
	case pool <- struct{}{}:
		defer func() { <-pool }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	catalog, err := s.fetchCatalog(ctx, key, carrier, city)
	if err == nil {
		catalog.index = delivery.NewPickupIndex(catalog.Points)
	}
	return catalog, err
}

// finishLoad закрывает рейс при любом итоге загрузки, в том числе при панике:
// иначе город навсегда остался бы в рейсе, и все запросы к нему ждали бы до срока.
func (s *Service) finishLoad(ctx context.Context, key, flightKey string, f *flight, err error) {
	defer f.cancel()
	f.err = err
	if errors.Is(f.err, context.DeadlineExceeded) {
		f.err = ErrSellerUnreachable.Wrap(f.err)
	}
	if f.err != nil && f.catalog == nil {
		f.catalog = &pickupCatalog{Failed: true, ExpiresAt: time.Now().Add(pickupFailureTTL)}
		s.storeCatalog(ctx, key, f.catalog, pickupFailureTTL)
	}
	s.mu.Lock()
	if f.catalog != nil {
		s.remember(key, f.catalog)
	}
	if s.flights[flightKey] == f {
		delete(s.flights, flightKey)
	}
	for _, owner := range f.owners {
		delete(s.selectionOwners, owner)
	}
	close(f.done)
	s.mu.Unlock()
}
