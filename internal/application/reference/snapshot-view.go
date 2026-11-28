package reference

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

// SnapshotView содержит страницу снимка с разобранными метаданными записей.
type SnapshotView struct {
	Snapshot
	EntryViews []SnapshotEntryView
}

// SnapshotEntryView передаёт пригодные метаданные и причину сбоя разбора.
type SnapshotEntryView struct {
	reference.EntryState
	Meta          *taxonomy.ValueMeta
	Directions    []string
	Order         int
	Label         string
	MetadataError error
}

type snapshotMetadata struct {
	taxonomy.ValueMeta
	Directions []string `json:"directions"`
	Order      int      `json:"order"`
	Label      string   `json:"label"`
}

// SnapshotView сохраняет пригодную часть метаданных и возвращает причину деградации для журнала.
func (s *Service) SnapshotView(ctx context.Context, code string, since *int64, cursor string) (SnapshotView, error) {
	snapshot, err := s.Snapshot(ctx, code, since, cursor)
	if err != nil {
		return SnapshotView{}, err
	}
	view := SnapshotView{Snapshot: snapshot, EntryViews: make([]SnapshotEntryView, 0, len(snapshot.Entries))}
	for _, entry := range snapshot.Entries {
		view.EntryViews = append(view.EntryViews, snapshotEntryView(entry))
	}
	return view, nil
}

func snapshotEntryView(entry reference.EntryState) SnapshotEntryView {
	var metadata snapshotMetadata
	cause := json.Unmarshal(entry.Metadata, &metadata)
	item := SnapshotEntryView{
		EntryState:    entry,
		Directions:    metadata.Directions,
		Order:         metadata.Order,
		Label:         metadata.Label,
		MetadataError: cause,
	}
	if meta := metadata.DisplayMeta(); entry.Status == reference.StatusConfirmed && meta != nil {
		if err := meta.Validate(entry.CanonicalName); err == nil {
			item.Meta = meta
		} else {
			item.MetadataError = errors.Join(item.MetadataError, err)
		}
	}
	if item.Directions == nil {
		item.Directions = []string{}
	}
	return item
}
