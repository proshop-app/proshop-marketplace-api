package fake

import (
	"context"
	"maps"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type productKey struct {
	tenant  ids.TenantID
	product ids.ProductID
}

type parkedKey struct {
	topic     string
	partition int
	offset    int64
}

// OutboxRow — задача outbox в памяти.
type OutboxRow struct {
	UnknownFailures int
	FailedAt        *time.Time
	FailureReason   string
	ID              int64
	Kind            string
	TenantID        ids.TenantID
	DedupKey        string
	Payload         []byte
	Attempts        int
	NextAt          time.Time
	DoneAt          *time.Time
	LastError       string
	CreatedAt       time.Time
}

type data struct {
	tenantPurges         map[ids.TenantID]ports.TenantPurgeCursor
	indexRebuild         ports.IndexRebuildProgress
	indexCapture         ports.JournalEpoch
	indexJournal         map[ports.OfferKey]ports.JournalEpoch
	indexTenants         map[ids.TenantID]ports.TenantIndexProgress
	databaseNow          func() time.Time
	revalidationFailures map[productKey]ports.RevalidationFailure
	features             *buyerFeaturesData
	storeCards           map[ids.TenantID]ports.StoreRecord
	directory            storeDirectory
	storeSummaryPending  map[productKey]bool
	storeRanked          map[productKey]summaryRank
	promotion            *promotionData
	moderation           *moderationData
	decisions            map[string]ports.EventDecision
	taxonomy             taxonomy.Definition
	taxonomyVersions     map[int64]taxonomy.Definition
	taxonomyRelease      *taxonomy.ReleaseRecord
	revalidations        []taxonomy.Revalidation
	participants         map[ids.TenantID]participant.State
	tenants              map[ids.TenantID]participant.TenantState
	products             map[productKey]catalog.ProductState
	signals              map[productKey]catalog.SignalsState
	outbox               []OutboxRow
	nextTaskID           int64
	nextParkedID         int64
	nextCheckoutNumber   int64
	processed            map[string]time.Time
	parked               map[parkedKey]ports.ParkedEvent
	buyers               map[ids.UUID]buyer.Buyer
	challenges           map[ids.UUID]buyer.ChallengeState
	carts                map[ids.UUID]cart.State
	cartAdds             map[cartAddKey]cartAddRecord
	checkouts            map[ids.UUID]checkout.State
	checkoutReadFailures map[ids.UUID]checkout.ReadFailure
	deferredWork         map[ids.UUID]time.Time
	leases               map[string]lease
	reference            *referenceData
	synonyms             *synonymData
}

type lease struct {
	holder string
	until  time.Time
}

// Store — хранилище в памяти: UnitOfWork, очередь задач и чистка по сроку.
type Store struct {
	lanePauses map[string]time.Time
	mu         sync.Mutex
	data       *data
	// FailCommit, если задан, возвращается вместо фиксации транзакции.
	FailCommit error
}

func (d *data) clone() *data {
	return &data{
		tenantPurges: maps.Clone(d.tenantPurges),
		indexRebuild: d.indexRebuild,
		indexCapture: d.indexCapture,
		indexJournal: maps.Clone(d.indexJournal),
		indexTenants: maps.Clone(d.indexTenants),
		databaseNow:  d.databaseNow,
		features:     d.features.clone(),
		storeCards:   maps.Clone(d.storeCards),
		directory: storeDirectory{
			revision: d.directory.revision,
			changes:  maps.Clone(d.directory.changes),
		},
		storeSummaryPending:  maps.Clone(d.storeSummaryPending),
		storeRanked:          maps.Clone(d.storeRanked),
		promotion:            d.promotion.clone(),
		moderation:           d.moderation.clone(),
		taxonomy:             d.taxonomy,
		revalidations:        slices.Clone(d.revalidations),
		revalidationFailures: maps.Clone(d.revalidationFailures),
		taxonomyVersions:     maps.Clone(d.taxonomyVersions),
		taxonomyRelease:      cloneRelease(d.taxonomyRelease),
		decisions:            maps.Clone(d.decisions),
		participants:         maps.Clone(d.participants),
		tenants:              maps.Clone(d.tenants),
		products:             maps.Clone(d.products),
		signals:              maps.Clone(d.signals),
		outbox:               append([]OutboxRow(nil), d.outbox...),
		nextTaskID:           d.nextTaskID,
		nextParkedID:         d.nextParkedID,
		nextCheckoutNumber:   d.nextCheckoutNumber,
		processed:            maps.Clone(d.processed),
		parked:               maps.Clone(d.parked),
		buyers:               maps.Clone(d.buyers),
		challenges:           maps.Clone(d.challenges),
		carts:                maps.Clone(d.carts),
		cartAdds:             maps.Clone(d.cartAdds),
		checkouts:            maps.Clone(d.checkouts),
		checkoutReadFailures: maps.Clone(d.checkoutReadFailures),
		deferredWork:         maps.Clone(d.deferredWork),
		leases:               maps.Clone(d.leases),
		reference:            d.reference.clone(),
		synonyms:             d.synonyms.clone(),
	}
}

// NewStore — пустое хранилище.
func NewStore() *Store {
	return &Store{data: &data{
		tenantPurges:         map[ids.TenantID]ports.TenantPurgeCursor{},
		indexTenants:         map[ids.TenantID]ports.TenantIndexProgress{},
		databaseNow:          time.Now,
		features:             newBuyerFeaturesData(),
		taxonomyVersions:     map[int64]taxonomy.Definition{},
		revalidationFailures: map[productKey]ports.RevalidationFailure{},
		storeCards:           map[ids.TenantID]ports.StoreRecord{},
		directory: storeDirectory{
			revision: 1,
			changes:  make(map[ids.TenantID]directoryChange),
		},
		storeSummaryPending:  map[productKey]bool{},
		storeRanked:          map[productKey]summaryRank{},
		promotion:            newPromotionData(),
		moderation:           newModerationData(),
		decisions:            map[string]ports.EventDecision{},
		participants:         map[ids.TenantID]participant.State{},
		tenants:              map[ids.TenantID]participant.TenantState{},
		products:             map[productKey]catalog.ProductState{},
		signals:              map[productKey]catalog.SignalsState{},
		processed:            map[string]time.Time{},
		parked:               map[parkedKey]ports.ParkedEvent{},
		buyers:               map[ids.UUID]buyer.Buyer{},
		challenges:           map[ids.UUID]buyer.ChallengeState{},
		carts:                map[ids.UUID]cart.State{},
		cartAdds:             map[cartAddKey]cartAddRecord{},
		checkouts:            map[ids.UUID]checkout.State{},
		checkoutReadFailures: map[ids.UUID]checkout.ReadFailure{},
		deferredWork:         map[ids.UUID]time.Time{},
		leases:               map[string]lease{},
		reference:            newReferenceData(),
	}}
}

// SetDatabaseClock задаёт часы fake-БД для проверки аренды без реального ожидания.
func (s *Store) SetDatabaseClock(clock ports.Clock) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.databaseNow = clock.Now
}

// Do выполняет fn на копии данных и фиксирует её, только если fn вернула nil.
func (s *Store) Do(ctx context.Context, fn func(ctx context.Context, tx ports.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	working := s.data.clone()
	scope := &tx{data: working}
	if err := fn(ctx, scope); err != nil {
		return err
	}
	if s.FailCommit != nil {
		return s.FailCommit
	}

	s.data = working
	for _, observe := range scope.afterCommit {
		observe()
	}

	return nil
}

func (s *Store) read(fn func(d *data)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn(s.data)
}

// SeedTenant кладёт запись реестра.
func (s *Store) SeedTenant(state participant.TenantState) {
	s.read(func(d *data) { d.tenants[state.TenantID] = state })
}

// SeedParticipant кладёт участника.
func (s *Store) SeedParticipant(state participant.State) {
	s.read(func(d *data) { d.participants[state.TenantID] = state })
}

// SeedProduct кладёт товар проекции.
func (s *Store) SeedProduct(state catalog.ProductState) {
	s.read(func(d *data) {
		key := productKey{state.TenantID, state.ProductID}
		d.products[key] = state
		d.storeRanked[key] = summaryRank{at: state.ProjectedAt, revision: state.Revision}
	})
}

// Participant возвращает сохранённого участника.
func (s *Store) Participant(id ids.TenantID) (participant.State, bool) {
	var (
		state participant.State
		ok    bool
	)

	s.read(func(d *data) { state, ok = d.participants[id] })

	return state, ok
}

// Tenant — запись реестра, если есть.
func (s *Store) Tenant(id ids.TenantID) (participant.TenantState, bool) {
	var (
		state participant.TenantState
		ok    bool
	)

	s.read(func(d *data) { state, ok = d.tenants[id] })

	return state, ok
}

// Product — товар проекции, если есть.
func (s *Store) Product(tenant ids.TenantID, product ids.ProductID) (catalog.ProductState, bool) {
	var (
		state catalog.ProductState
		ok    bool
	)

	s.read(func(d *data) { state, ok = d.products[productKey{tenant, product}] })

	return state, ok
}

// Signals — сигналы товара, если есть.
func (s *Store) Signals(tenant ids.TenantID, product ids.ProductID) (catalog.SignalsState, bool) {
	var (
		state catalog.SignalsState
		ok    bool
	)

	s.read(func(d *data) { state, ok = d.signals[productKey{tenant, product}] })

	return state, ok
}

// OutboxRows возвращает копию очереди для проверки сценариев.
func (s *Store) OutboxRows() []OutboxRow {
	var rows []OutboxRow

	s.read(func(d *data) { rows = append(rows, d.outbox...) })

	return rows
}

// Processed — событие отмечено обработанным.
func (s *Store) Processed(eventID string) bool {
	var ok bool

	s.read(func(d *data) { _, ok = d.processed[eventID] })

	return ok
}

// ParkedEvents — отравленные сообщения.
func (s *Store) ParkedEvents() []ports.ParkedEvent {
	var events []ports.ParkedEvent

	s.read(func(d *data) {
		for _, event := range d.parked {
			events = append(events, event)
		}
	})

	sort.Slice(events, func(i, j int) bool { return events[i].Offset < events[j].Offset })

	return events
}

// Acquire берёт аренду, если она свободна, истекла или уже у holder.
func (s *Store) Acquire(_ context.Context, name, holder string, ttl time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	if current, ok := s.data.leases[name]; ok && current.holder != holder && current.until.After(now) {
		return false, nil
	}

	s.data.leases[name] = lease{holder: holder, until: now.Add(ttl)}

	return true, nil
}

// Release отпускает аренду holder.
func (s *Store) Release(_ context.Context, name, holder string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if current, ok := s.data.leases[name]; ok && current.holder == holder {
		delete(s.data.leases, name)
	}

	return nil
}

// SeedCart кладёт корзину.
func (s *Store) SeedCart(state cart.State) {
	s.read(func(d *data) { d.carts[state.BuyerID] = state })
}

// Cart — корзина покупателя, если есть.
func (s *Store) Cart(buyerID ids.UUID) (cart.State, bool) {
	var (
		state cart.State
		ok    bool
	)

	s.read(func(d *data) { state, ok = d.carts[buyerID] })

	return state, ok
}

// Challenge — проверка входа, если есть.
func (s *Store) Challenge(id ids.UUID) (buyer.ChallengeState, bool) {
	var (
		state buyer.ChallengeState
		ok    bool
	)

	s.read(func(d *data) { state, ok = d.challenges[id] })

	return state, ok
}

// Buyers — все покупатели.
func (s *Store) Buyers() []buyer.Buyer {
	var list []buyer.Buyer

	s.read(func(d *data) {
		for _, b := range d.buyers {
			list = append(list, b)
		}
	})

	return list
}

// Checkout — покупка, если есть.
func (s *Store) Checkout(id ids.UUID) (checkout.State, bool) {
	var (
		state checkout.State
		ok    bool
	)

	s.read(func(d *data) { state, ok = d.checkouts[id] })

	return state, ok
}

// RemoveParticipant моделирует исчезнувшую запись проекции.
func (s *Store) RemoveParticipant(id ids.TenantID) {
	s.read(func(d *data) { delete(d.participants, id) })
}

// RemoveTenant моделирует исчезнувшую запись реестра.
func (s *Store) RemoveTenant(id ids.TenantID) {
	s.read(func(d *data) { delete(d.tenants, id) })
}

// RemoveProduct моделирует отсутствие проекции товара.
func (s *Store) RemoveProduct(tenant ids.TenantID, product ids.ProductID) {
	s.read(func(d *data) { delete(d.products, productKey{tenant, product}) })
}

// RemoveVerdict моделирует ещё не оценённое предложение.
func (s *Store) RemoveVerdict(tenant ids.TenantID, product ids.ProductID) {
	s.read(func(d *data) { delete(d.moderation.verdicts, productKey{tenant, product}) })
}

// FailCheckoutRead имитирует ошибку разбора сохранённой покупки или группы.
func (s *Store) FailCheckoutRead(id ids.UUID, tenant ids.TenantID, cause error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reason := checkout.ReadGroup
	if tenant == "" {
		reason = checkout.ReadHeader
	}
	s.data.checkoutReadFailures[id] = checkout.ReadFailure{
		ID:       id,
		BuyerID:  s.data.checkouts[id].BuyerID,
		TenantID: tenant,
		Cause:    cause,
		Reason:   reason,
	}
}
