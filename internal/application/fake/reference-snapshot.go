package fake

import (
	"context"
	"slices"
	"sort"

	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type snapshotVersion struct {
	row      reference.SnapshotRow
	revision int64
}

func (r references) SnapshotHeads(ctx context.Context, codes []string) (map[string]reference.SnapshotHead, error) {
	heads := make(map[string]reference.SnapshotHead, len(codes))
	for _, code := range codes {
		if dict, err := r.Dictionary(ctx, code); err == nil {
			state := dict.State()
			heads[code] = reference.SnapshotHead{Kind: state.Kind, Revision: state.Revision}
		}
	}
	return heads, nil
}

func (r references) BatchSnapshotEntries(
	ctx context.Context,
	revisions map[string]int64,
	after int64,
	limit int,
	visit func(string, reference.SnapshotRow) (bool, error),
) error {
	type batchRow struct {
		code string
		row  reference.SnapshotRow
	}
	var batch []batchRow
	for code, revision := range revisions {
		rows, err := r.SnapshotEntries(ctx, code, revision, after, limit)
		if err != nil {
			return err
		}
		for _, row := range rows {
			batch = append(batch, batchRow{code: code, row: row})
		}
	}
	sort.Slice(batch, func(i, j int) bool { return batch[i].row.Position < batch[j].row.Position })
	for _, item := range batch[:min(len(batch), limit)] {
		more, err := visit(item.code, item.row)
		if !more || err != nil {
			return err
		}
	}
	return nil
}

func (r references) SnapshotChanges(
	_ context.Context,
	dictionary string,
	since, revision, after int64,
	limit int,
) ([]reference.SnapshotRow, error) {
	return r.snapshotPage(dictionary, revision, after, limit, func(version snapshotVersion) bool {
		return version.revision > since
	}), nil
}

func (r references) SnapshotEntries(
	_ context.Context,
	dictionary string,
	revision, after int64,
	limit int,
) ([]reference.SnapshotRow, error) {
	return r.snapshotPage(dictionary, revision, after, limit, func(version snapshotVersion) bool {
		return version.row.State != nil && version.row.State.Status == reference.StatusConfirmed
	}), nil
}

func (r references) snapshotPage(
	dictionary string,
	revision, after int64,
	limit int,
	matches func(snapshotVersion) bool,
) []reference.SnapshotRow {
	versions := map[ids.UUID]snapshotVersion{}
	var position int64
	for _, change := range r.d.reference.changes {
		for _, image := range change.Forward {
			position++
			if change.Dictionary != dictionary || change.Revision > revision {
				continue
			}
			versions[image.ID] = snapshotVersion{
				row: reference.SnapshotRow{
					ID:       image.ID,
					Position: position,
					State:    image.State,
				},
				revision: change.Revision,
			}
		}
	}

	var page []snapshotVersion
	for _, version := range versions {
		if version.row.Position > after && matches(version) {
			page = append(page, version)
		}
	}
	sort.Slice(page, func(i, j int) bool { return page[i].row.Position < page[j].row.Position })

	// Копии нужны только для записей, которые вышли из хранилища на этой странице.
	result := make([]reference.SnapshotRow, 0, min(len(page), limit))
	for _, version := range page[:min(len(page), limit)] {
		row := version.row
		if row.State != nil {
			state := *row.State
			state.Revision = version.revision
			state.Metadata = slices.Clone(state.Metadata)
			state.Aliases = slices.Clone(state.Aliases)
			row.State = &state
		}
		result = append(result, row)
	}
	return result
}
