package postgres

import (
	"context"
	"encoding/json"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"

	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
)

const (
	// При position > курсора расстояние от него растёт в том же порядке, что и position.
	// GiST обходит ближайшие подходящие версии без сортировки и чтения истории страницы.
	selectSnapshotEntries = `
		SELECT entry_id, position, revision, state
		FROM reference.snapshot_versions
		WHERE dictionary_code = $1 AND validity @> $2::bigint AND position > $3
			AND state IS NOT NULL AND state->>'status' = 'confirmed'
		ORDER BY position <-> $3
		LIMIT $4`

	selectSnapshotChanges = `
		SELECT entry_id, position, revision, state
		FROM reference.snapshot_versions
		WHERE dictionary_code = $1 AND revision > $2 AND validity @> $3::bigint AND position > $4
		ORDER BY position <-> $4
		LIMIT $5`

	selectSnapshotHeads = `
		SELECT code, kind, revision FROM reference.dictionaries WHERE code = ANY($1::text[])`

	// GiST ограничивает обход каждого словаря. До общего LIMIT сортируются
	// позиции, а JSONB читается по первичному ключу только для итоговой страницы.
	selectBatchSnapshotEntries = `
		WITH page AS MATERIALIZED (
			SELECT version.position
			FROM unnest($1::text[], $2::bigint[]) AS target(code, revision)
			CROSS JOIN LATERAL (
				SELECT position FROM reference.snapshot_versions
				WHERE dictionary_code = target.code AND validity @> target.revision AND position > $3
					AND state IS NOT NULL AND state->>'status' = 'confirmed'
				ORDER BY position <-> $3
				LIMIT $4
			) version
			ORDER BY version.position
			LIMIT $4
		)
		SELECT version.dictionary_code, version.entry_id, version.position, version.revision, version.state
		FROM page JOIN reference.snapshot_versions version USING (position)
		ORDER BY page.position`
)

// SnapshotHeads читает вид и ревизию всех выбранных словарей одним запросом.
func (r *References) SnapshotHeads(ctx context.Context, codes []string) (map[string]reference.SnapshotHead, error) {
	return readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: selectSnapshotHeads, args: []any{codes}},
		func(rows core.Rows) (map[string]reference.SnapshotHead, error) {
			heads := make(map[string]reference.SnapshotHead, len(codes))
			for rows.Next() {
				var code string
				var head reference.SnapshotHead
				if err := rows.Scan(&code, &head.Kind, &head.Revision); err != nil {
					return nil, err
				}
				heads[code] = head
			}
			return heads, nil
		},
	)
}

// BatchSnapshotEntries передаёт по одной записи из общей страницы.
func (r *References) BatchSnapshotEntries(
	ctx context.Context,
	revisions map[string]int64,
	after int64,
	limit int,
	visit func(string, reference.SnapshotRow) (bool, error),
) error {
	codes := make([]string, 0, len(revisions))
	targets := make([]int64, 0, len(revisions))
	for code, revision := range revisions {
		codes = append(codes, code)
		targets = append(targets, revision)
	}
	args := []any{codes, targets, after, limit}
	return r.connection.QueryNative(ctx, selectBatchSnapshotEntries, args, func(rows core.Rows) error {
		for rows.Next() {
			var code string
			row, err := scanSnapshotRow(rows, &code)
			if err != nil {
				return err
			}
			more, err := visit(code, row)
			if err != nil || !more {
				return err
			}
		}
		return nil
	})
}

// SnapshotEntries читает подтверждённые записи на заданной ревизии.
func (r *References) SnapshotEntries(
	ctx context.Context,
	dictionary string,
	revision, after int64,
	limit int,
) ([]reference.SnapshotRow, error) {
	return r.snapshotRows(ctx, selectSnapshotEntries, dictionary, revision, after, limit)
}

// SnapshotChanges читает последние версии изменившихся записей, включая удаления.
func (r *References) SnapshotChanges(
	ctx context.Context,
	dictionary string,
	since, revision, after int64,
	limit int,
) ([]reference.SnapshotRow, error) {
	return r.snapshotRows(ctx, selectSnapshotChanges, dictionary, since, revision, after, limit)
}

func (r *References) snapshotRows(ctx context.Context, query string, args ...any) ([]reference.SnapshotRow, error) {
	return readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: query, args: args},
		func(rows core.Rows) ([]reference.SnapshotRow, error) {
			var page []reference.SnapshotRow
			for rows.Next() {
				row, err := scanSnapshotRow(rows)
				if err != nil {
					return nil, err
				}
				page = append(page, row)
			}
			return page, nil
		},
	)
}

func scanSnapshotRow(rows rowScanner, prefix ...any) (reference.SnapshotRow, error) {
	var row reference.SnapshotRow
	var revision int64
	var raw []byte
	if err := rows.Scan(append(prefix, &row.ID, &row.Position, &revision, &raw)...); err != nil {
		return row, err
	}
	if raw != nil {
		var state reference.EntryState
		if err := json.Unmarshal(raw, &state); err != nil {
			return row, err
		}
		state.Revision = revision
		row.State = &state
	}
	return row, nil
}
