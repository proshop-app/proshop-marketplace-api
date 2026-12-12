package postgres

import (
	"context"
	"fmt"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"

	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	entryColumns = `
		e.id, e.dictionary_code, e.canonical_name, e.canonical_key, e.status, e.merged_into, e.source,
		e.metadata, e.occurrences, e.revision, e.version, e.created_at, e.updated_at`

	selectReferenceEntry = `
		SELECT ` + entryColumns + `
		FROM reference.entries e
		WHERE e.dictionary_code = $1 AND e.id = $2`

	selectReferenceEntries = `
		SELECT ` + entryColumns + `
		FROM reference.entries e
		WHERE e.dictionary_code = $1 AND e.id = ANY($2::uuid[])
		ORDER BY e.id`

	selectAllReferenceEntries = `
		SELECT ` + entryColumns + `
		FROM reference.entries e
		WHERE e.dictionary_code = $1
		ORDER BY e.id`

	selectConfirmedEntries = `
		SELECT ` + entryColumns + `
		FROM reference.entries e
		WHERE e.dictionary_code = $1 AND e.status = 'confirmed'
		ORDER BY e.id`

	listReferenceEntries = `
		SELECT ` + entryColumns + `
		FROM reference.entries e
		WHERE e.dictionary_code = $1 AND ($2 = '' OR e.status = $2)
		ORDER BY e.occurrences DESC, e.canonical_key, e.id
		LIMIT $3 OFFSET $4`

	countReferenceEntries = `
		SELECT count(*)
		FROM reference.entries
		WHERE dictionary_code = $1 AND ($2 = '' OR status = $2)`

	selectMergedInto = `
		SELECT ` + entryColumns + `
		FROM reference.entries e
		WHERE e.dictionary_code = $1 AND e.merged_into = $2
		ORDER BY e.id`

	selectEntryByAlias = `
		SELECT ` + entryColumns + `
		FROM reference.entries e
		JOIN reference.aliases a ON a.entry_id = e.id
		WHERE a.dictionary_code = $1 AND a.id = $2`

	selectKeyOwners = `
		SELECT key, entry_id
		FROM reference.aliases
		WHERE dictionary_code = $1 AND key = ANY($2::text[])`

	selectEntryAliases = `
		SELECT entry_id, id, text, key, kind, COALESCE(locale, ''), source, weight
		FROM reference.aliases
		WHERE entry_id = ANY($1::uuid[])
		ORDER BY entry_id, key`

	countReferenceStatus = `
		SELECT count(*)
		FROM reference.entries
		WHERE dictionary_code = $1 AND status = $2`
)

// Entry — запись словаря с вариантами.
func (r *References) Entry(ctx context.Context, dictionary string, id ids.UUID) (*reference.Entry, error) {
	if _, err := ids.ParseUUID(string(id)); err != nil {
		return nil, reference.ErrEntryNotFound
	}
	entries, err := r.entries(ctx, selectReferenceEntry, dictionary, string(id))
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, reference.ErrEntryNotFound
	}
	return entries[0], nil
}

// Entries — записи по id; отсутствующих в ответе нет.
func (r *References) Entries(ctx context.Context, dictionary string, list []ids.UUID) ([]*reference.Entry, error) {
	if len(list) == 0 {
		return nil, nil
	}
	return r.entries(ctx, selectReferenceEntries, dictionary, uuidStrings(list))
}

// AllEntries — все записи словаря для полного снимка.
func (r *References) AllEntries(ctx context.Context, dictionary string) ([]*reference.Entry, error) {
	return r.entries(ctx, selectAllReferenceEntries, dictionary)
}

// ConfirmedEntries читает только записи, доступные для выбора по таксономии.
func (r *References) ConfirmedEntries(ctx context.Context, dictionary string) ([]*reference.Entry, error) {
	return r.entries(ctx, selectConfirmedEntries, dictionary)
}

// List — страница записей по частоте встреч.
func (r *References) List(
	ctx context.Context,
	dictionary string,
	filter reference.ListFilter,
) ([]*reference.Entry, int, error) {
	var total int
	status := string(filter.Status)
	if err := r.connection.ScanNative(ctx, countReferenceEntries, []any{dictionary, status}, &total); err != nil {
		return nil, 0, fmt.Errorf("записи %s: %w", dictionary, err)
	}
	entries, err := r.entries(ctx, listReferenceEntries, dictionary, status, filter.Limit, filter.Offset)
	return entries, total, err
}

// MergedInto — записи, объединённые в id.
func (r *References) MergedInto(ctx context.Context, dictionary string, id ids.UUID) ([]*reference.Entry, error) {
	return r.entries(ctx, selectMergedInto, dictionary, string(id))
}

// EntryByAlias — запись, которой принадлежит вариант.
func (r *References) EntryByAlias(ctx context.Context, dictionary string, alias ids.UUID) (*reference.Entry, error) {
	if _, err := ids.ParseUUID(string(alias)); err != nil {
		return nil, reference.ErrAliasNotFound
	}
	entries, err := r.entries(ctx, selectEntryByAlias, dictionary, string(alias))
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, reference.ErrAliasNotFound
	}
	return entries[0], nil
}

// KeyOwners — владельцы занятых ключей.
func (r *References) KeyOwners(ctx context.Context, dictionary string, keys []string) (map[string]ids.UUID, error) {
	result, err := readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: selectKeyOwners, args: []any{dictionary, keys}},
		func(rows core.Rows) (map[string]ids.UUID, error) {
			owners := map[string]ids.UUID{}
			for rows.Next() {
				var key, owner string
				if err := rows.Scan(&key, &owner); err != nil {
					return nil, err
				}
				owners[key] = ids.UUID(owner)
			}
			return owners, nil
		},
	)
	if err != nil {
		return result, fmt.Errorf("ключи %s: %w", dictionary, err)
	}
	return result, nil
}

// CountStatus — записей словаря в статусе.
func (r *References) CountStatus(ctx context.Context, dictionary string, status reference.Status) (int64, error) {
	var count int64
	args := []any{dictionary, string(status)}
	if err := r.connection.ScanNative(ctx, countReferenceStatus, args, &count); err != nil {
		return 0, fmt.Errorf("записи %s в статусе %s: %w", dictionary, status, err)
	}
	return count, nil
}

// entries — записи по запросу с entryColumns и их варианты вторым запросом.
func (r *References) entries(ctx context.Context, query string, args ...any) ([]*reference.Entry, error) {
	states, err := readNativeRows(ctx, r.connection, nativeStatement{text: query, args: args}, scanEntries)
	if err != nil {
		return nil, fmt.Errorf("записи реестра: %w", err)
	}
	if len(states) == 0 {
		return nil, nil
	}
	aliases, err := r.aliases(ctx, states)
	if err != nil {
		return nil, err
	}
	out := make([]*reference.Entry, 0, len(states))
	for _, state := range states {
		state.Aliases = aliases[state.ID]
		out = append(out, reference.RestoreEntry(state))
	}
	return out, nil
}

func scanEntries(rows core.Rows) ([]reference.EntryState, error) {
	var states []reference.EntryState
	for rows.Next() {
		state, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		states = append(states, state)
	}
	return states, nil
}

func (r *References) aliases(
	ctx context.Context,
	states []reference.EntryState,
) (map[ids.UUID][]reference.AliasState, error) {
	list := make([]string, 0, len(states))
	for _, state := range states {
		list = append(list, string(state.ID))
	}
	result, err := readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: selectEntryAliases, args: []any{list}},
		func(rows core.Rows) (map[ids.UUID][]reference.AliasState, error) {
			out := map[ids.UUID][]reference.AliasState{}
			for rows.Next() {
				var (
					alias                   reference.AliasState
					entry, id, kind, source string
				)
				err := rows.Scan(&entry, &id, &alias.Text, &alias.Key, &kind, &alias.Locale, &source, &alias.Weight)
				if err != nil {
					return nil, err
				}
				alias.ID, alias.Kind, alias.Source = ids.UUID(id), reference.AliasKind(kind), reference.Source(source)
				out[ids.UUID(entry)] = append(out[ids.UUID(entry)], alias)
			}
			return out, nil
		},
	)
	if err != nil {
		return result, fmt.Errorf("варианты реестра: %w", err)
	}
	return result, nil
}

func scanEntry(row rowScanner) (reference.EntryState, error) {
	var (
		state          reference.EntryState
		id, status     string
		source         string
		merged         *string
		metadata       []byte
		dictionaryCode string
	)
	err := row.Scan(
		&id,
		&dictionaryCode,
		&state.CanonicalName,
		&state.CanonicalKey,
		&status,
		&merged,
		&source,
		&metadata,
		&state.Occurrences,
		&state.Revision,
		&state.Version,
		&state.CreatedAt,
		&state.UpdatedAt,
	)
	if err != nil {
		return state, fmt.Errorf("запись реестра: %w", err)
	}
	state.ID, state.Dictionary = ids.UUID(id), dictionaryCode
	state.Status, state.Source = reference.Status(status), reference.Source(source)
	state.Metadata = metadata
	if merged != nil {
		state.MergedInto = ids.UUID(*merged)
	}
	state.CreatedAt, state.UpdatedAt = state.CreatedAt.UTC(), state.UpdatedAt.UTC()
	return state, nil
}
