package fake

import (
	"maps"
	"slices"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake/messaging"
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
	taxonomy             taxonomy.Definition
	taxonomyVersions     map[int64]taxonomy.Definition
	taxonomyRelease      *taxonomy.ReleaseRecord
	revalidations        []taxonomy.Revalidation
	participants         map[ids.TenantID]participant.State
	tenants              map[ids.TenantID]participant.TenantState
	products             map[productKey]catalog.ProductState
	signals              map[productKey]catalog.SignalsState
	outbox               []transaction.OutboxRow
	nextTaskID           int64
	nextCheckoutNumber   int64
	events               messaging.Events
	processed            map[string]time.Time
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

func (d *data) clone() *data {
	result := &data{
		returnSubmissions:    maps.Clone(d.returnSubmissions),
		returnSnapshots:      maps.Clone(d.returnSnapshots),
		databaseNow:          d.databaseNow,
		participants:         maps.Clone(d.participants),
		tenants:              maps.Clone(d.tenants),
		products:             maps.Clone(d.products),
		signals:              maps.Clone(d.signals),
		outbox:               append([]transaction.OutboxRow(nil), d.outbox...),
		nextTaskID:           d.nextTaskID,
		nextCheckoutNumber:   d.nextCheckoutNumber,
		events:               d.events.Clone(),
		processed:            maps.Clone(d.processed),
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
	d.copyCatalog(result)
	d.copyProjections(result)
	return result
}

// NewStore — пустое хранилище.
func NewStore() *Store {
	data := &data{
		returnSubmissions:    make(map[returnSubmissionKey][]byte),
		returnSnapshots:      make(map[returnIdentity]returns.Record),
		tenantPurges:         map[ids.TenantID]ports.TenantPurgeCursor{},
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
		participants:         map[ids.TenantID]participant.State{},
		tenants:              map[ids.TenantID]participant.TenantState{},
		products:             map[productKey]catalog.ProductState{},
		signals:              map[productKey]catalog.SignalsState{},
		events:               messaging.NewEvents(),
		processed:            map[string]time.Time{},
		buyers:               map[ids.UUID]buyer.Buyer{},
		challenges:           map[ids.UUID]buyer.ChallengeState{},
		carts:                map[ids.UUID]cart.State{},
		cartAdds:             map[cartAddKey]cartAddRecord{},
		checkouts:            map[ids.UUID]checkout.State{},
		checkoutReadFailures: map[ids.UUID]checkout.ReadFailure{},
		deferredWork:         map[ids.UUID]time.Time{},
		leases:               map[string]lease{},
		reference:            newReferenceData(),
	}
	data.initCatalog()
	return &Store{data: data}
}

func (d *data) copyCatalog(result *data) {
	result.itemLinks = maps.Clone(d.itemLinks)
	result.itemKeys = maps.Clone(d.itemKeys)
	result.itemCodes = maps.Clone(d.itemCodes)
	result.itemRecords = maps.Clone(d.itemRecords)
	result.nextItem = d.nextItem
	result.indexRebuild = d.indexRebuild
	result.indexCapture = d.indexCapture
	result.indexJournal = maps.Clone(d.indexJournal)
	result.indexTenants = maps.Clone(d.indexTenants)
}

func (d *data) copyProjections(result *data) {
	result.tenantPurges = maps.Clone(d.tenantPurges)
	result.features = d.features.clone()
	result.storeCards = maps.Clone(d.storeCards)
	result.directory = storeDirectory{
		revision: d.directory.revision,
		changes:  maps.Clone(d.directory.changes),
	}
	result.storeSummaryPending = maps.Clone(d.storeSummaryPending)
	result.storeRanked = maps.Clone(d.storeRanked)
	result.promotion = d.promotion.clone()
	result.moderation = d.moderation.clone()
	result.taxonomy = d.taxonomy
	result.revalidations = slices.Clone(d.revalidations)
	result.revalidationFailures = maps.Clone(d.revalidationFailures)
	result.taxonomyVersions = maps.Clone(d.taxonomyVersions)
	result.taxonomyRelease = cloneRelease(d.taxonomyRelease)
}

func (d *data) initCatalog() {
	d.itemLinks = map[ids.OfferID]catalog.ItemCandidates{}
	d.itemKeys = map[string]catalog.ItemCandidate{}
	d.itemCodes = map[string]catalog.ItemCandidate{}
	d.itemRecords = map[int64]catalog.ItemCandidate{}
	d.indexTenants = map[ids.TenantID]ports.TenantIndexProgress{}
}
