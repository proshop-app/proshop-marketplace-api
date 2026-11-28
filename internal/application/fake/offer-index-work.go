package fake

import (
	"context"
	"sort"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type offerIndexWork struct {
	d *data
}

func (t *tx) OfferIndexWork() ports.OfferIndexWork {
	return offerIndexWork{d: t.data}
}

func (r offerIndexWork) BeginRebuild(
	_ context.Context,
	generation string,
) (ports.IndexRebuildProgress, error) {
	if r.d.indexRebuild.Generation != generation {
		r.d.indexRebuild = ports.IndexRebuildProgress{Generation: generation}
		r.d.indexCapture = ports.JournalMain
		r.d.indexJournal = make(map[ports.OfferKey]ports.JournalEpoch)
	}
	return r.d.indexRebuild, nil
}

func (r offerIndexWork) SaveRebuild(_ context.Context, from, to ports.IndexRebuildProgress) error {
	if from != r.d.indexRebuild || from.Complete {
		return ports.ErrOfferIndexProgressConflict
	}
	r.d.indexRebuild = to
	return nil
}

func (r offerIndexWork) RotateJournal(_ context.Context, generation string) error {
	if r.d.indexRebuild.Generation != generation || !r.d.indexRebuild.Complete {
		return ports.ErrOfferIndexProgressConflict
	}
	if r.d.indexCapture == ports.JournalMain {
		r.d.indexCapture = ports.JournalTail
	}
	return nil
}

func (r offerIndexWork) SealRebuild(_ context.Context, generation string) error {
	if r.d.indexRebuild.Generation != generation || !r.d.indexRebuild.Complete {
		return ports.ErrOfferIndexProgressConflict
	}
	r.d.indexCapture = ports.JournalSealed
	return nil
}

func (r offerIndexWork) Journal(
	_ context.Context,
	generation string,
	epoch ports.JournalEpoch,
	limit int,
) ([]ports.OfferKey, error) {
	if generation != r.d.indexRebuild.Generation {
		return nil, nil
	}
	keys := make([]ports.OfferKey, 0, len(r.d.indexJournal))
	for key, stored := range r.d.indexJournal {
		if stored == epoch {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].TenantID == keys[j].TenantID {
			return keys[i].ProductID < keys[j].ProductID
		}
		return keys[i].TenantID < keys[j].TenantID
	})
	return keys[:min(len(keys), limit)], nil
}

func (r offerIndexWork) AcknowledgeJournal(
	_ context.Context,
	generation string,
	epoch ports.JournalEpoch,
	keys []ports.OfferKey,
) error {
	if generation != r.d.indexRebuild.Generation {
		return nil
	}
	for _, key := range keys {
		if r.d.indexJournal[key] == epoch {
			delete(r.d.indexJournal, key)
		}
	}
	return nil
}

func (r offerIndexWork) TenantProgress(
	_ context.Context,
	tenant ids.TenantID,
) (ports.TenantIndexProgress, int64, error) {
	progress, exists := r.d.indexTenants[tenant]
	if !exists {
		progress.Complete = true
	}
	version := r.d.participants[tenant].Version + r.d.tenants[tenant].Version
	return progress, version, nil
}

func (r offerIndexWork) SaveTenant(_ context.Context, tenant ids.TenantID, progress ports.TenantIndexProgress) error {
	if progress.Revision != r.d.indexTenants[tenant].Revision {
		return ports.ErrOfferIndexProgressConflict
	}
	progress.Revision++
	r.d.indexTenants[tenant] = progress
	return nil
}
