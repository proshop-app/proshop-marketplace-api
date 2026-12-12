package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
)

const (
	insertReferenceDictionary = `
		INSERT INTO reference.dictionaries (code, kind, identity, alias_kinds, limits)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (code) DO NOTHING`

	dictionaryColumns = `code, kind, identity, alias_kinds, limits, revision, entries`

	// lockDictionary сериализует мутации словаря: ревизии одного словаря
	// фиксируются в порядке возрастания, дельта since ничего не пропускает.
	lockDictionary = `
		SELECT ` + dictionaryColumns + `
		FROM reference.dictionaries
		WHERE code = $1
		FOR UPDATE`

	selectDictionary = `
		SELECT ` + dictionaryColumns + `
		FROM reference.dictionaries
		WHERE code = $1`

	selectDictionaries = `
		SELECT ` + dictionaryColumns + `
		FROM reference.dictionaries
		ORDER BY code`

	selectDictionaryRevisions = `
		SELECT code, revision FROM reference.dictionaries WHERE code = ANY($1::text[])`

	updateDictionary = `
		UPDATE reference.dictionaries
		SET revision = $2,
			entries = $3,
			updated_at = now()
		WHERE code = $1`
)

// CreateDictionary создаёт заголовок, не меняя настройки уже существующего словаря.
func (r *References) CreateDictionary(ctx context.Context, state reference.DictionaryState) (bool, error) {
	limits, err := json.Marshal(state.Limits)
	if err != nil {
		return false, err
	}
	kinds := make([]string, 0, len(state.AliasKinds))
	for _, kind := range state.AliasKinds {
		kinds = append(kinds, string(kind))
	}
	result, err := r.connection.ExecNative(
		ctx,
		insertReferenceDictionary,
		state.Code,
		string(state.Kind),
		state.Identity,
		kinds,
		string(limits),
	)
	if err != nil {
		return false, err
	}
	return result == 1, nil
}

// LockDictionary — словарь с блокировкой строки до конца транзакции.
func (r *References) LockDictionary(ctx context.Context, code string) (*reference.Dictionary, error) {
	return r.dictionary(ctx, lockDictionary, code)
}

// Dictionary — словарь без блокировки.
func (r *References) Dictionary(ctx context.Context, code string) (*reference.Dictionary, error) {
	return r.dictionary(ctx, selectDictionary, code)
}

// Dictionaries — все словари по коду.
func (r *References) Dictionaries(ctx context.Context) ([]*reference.Dictionary, error) {
	result, err := readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: selectDictionaries},
		func(rows core.Rows) ([]*reference.Dictionary, error) {
			var out []*reference.Dictionary
			for rows.Next() {
				dict, err := scanDictionary(rows)
				if err != nil {
					return nil, err
				}
				out = append(out, dict)
			}
			return out, nil
		},
	)
	if err != nil {
		return result, fmt.Errorf("словари реестра: %w", err)
	}
	return result, nil
}

// DictionaryRevisions читает головы выбранных словарей одним запросом.
func (r *References) DictionaryRevisions(ctx context.Context, codes []string) (map[string]int64, error) {
	return readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: selectDictionaryRevisions, args: []any{codes}},
		func(rows core.Rows) (map[string]int64, error) {
			out := make(map[string]int64, len(codes))
			for rows.Next() {
				var code string
				var revision int64
				if err := rows.Scan(&code, &revision); err != nil {
					return nil, err
				}
				out[code] = revision
			}
			return out, nil
		},
	)
}

// SaveDictionary переносит голову журнала и счётчик записей; строка уже заблокирована.
func (r *References) SaveDictionary(ctx context.Context, dict *reference.Dictionary) error {
	state := dict.State()
	if _, err := r.connection.ExecNative(ctx, updateDictionary, state.Code, state.Revision, state.Entries); err != nil {
		return fmt.Errorf("словарь %s: %w", state.Code, err)
	}
	if r.wake != nil {
		r.wake(ports.TaxonomySelectionWork, time.Time{})
	}
	return nil
}

func (r *References) dictionary(ctx context.Context, query, code string) (*reference.Dictionary, error) {
	dict, err := readNativeRow(ctx, r.connection, nativeStatement{text: query, args: []any{code}}, scanDictionary)
	if core.NotFound(err) {
		return nil, reference.ErrDictionaryNotFound
	}
	return dict, err
}

func scanDictionary(row rowScanner) (*reference.Dictionary, error) {
	var (
		state  reference.DictionaryState
		kind   string
		kinds  []string
		limits []byte
	)
	err := row.Scan(
		&state.Code,
		&kind,
		&state.Identity,
		&kinds,
		&limits,
		&state.Revision,
		&state.Entries,
	)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(limits, &state.Limits); err != nil {
		return nil, fmt.Errorf("лимиты словаря %s: %w", state.Code, err)
	}
	state.Kind = reference.Kind(kind)
	for _, k := range kinds {
		state.AliasKinds = append(state.AliasKinds, reference.AliasKind(k))
	}
	return reference.RestoreDictionary(state), nil
}
