package fake

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake/transaction"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type data struct {
	returnSubmissions    map[returnSubmissionKey][]byte
	returnSnapshots      map[returnIdentity]returns.Record
	itemLinks            map[ids.OfferID]catalog.ItemCandidates
	itemKeys             map[string]catalog.ItemCandidate
	itemCodes            map[string]catalog.ItemCandidate
	itemRecords          map[int64]catalog.ItemCandidate
	nextItem             int64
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
		returnSubmissions: maps.Clone(d.returnSubmissions),
		returnSnapshots:   maps.Clone(d.returnSnapshots),
		itemLinks:         maps.Clone(d.itemLinks),
		itemKeys:          maps.Clone(d.itemKeys),
		itemCodes:         maps.Clone(d.itemCodes),
		itemRecords:       maps.Clone(d.itemRecords),
		nextItem:          d.nextItem,
		tenantPurges:      maps.Clone(d.tenantPurges),
		indexRebuild:      d.indexRebuild,
		indexCapture:      d.indexCapture,
		indexJournal:      maps.Clone(d.indexJournal),
		indexTenants:      maps.Clone(d.indexTenants),
		databaseNow:       d.databaseNow,
		features:          d.features.clone(),
		storeCards:        maps.Clone(d.storeCards),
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
		returnSubmissions:    make(map[returnSubmissionKey][]byte),
		returnSnapshots:      make(map[returnIdentity]returns.Record),
		itemLinks:            map[ids.OfferID]catalog.ItemCandidates{},
		itemKeys:             map[string]catalog.ItemCandidate{},
		itemCodes:            map[string]catalog.ItemCandidate{},
		itemRecords:          map[int64]catalog.ItemCandidate{},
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

	scope := &tx{data: s.data.clone()}
	memory := transaction.Memory[ports.Tx]{
		Repositories: scope,
		Commit: func() error {
			if s.FailCommit != nil {
				return s.FailCommit
			}
			s.data = scope.data
			return nil
		},
		Hooks: &scope.hooks,
	}
	return memory.Do(ctx, fn)
}

func (s *Store) read(fn func(d *data)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn(s.data)
}
