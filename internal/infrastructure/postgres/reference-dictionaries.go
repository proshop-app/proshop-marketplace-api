package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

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
	result, err := core.ExecSQL(
		ctx,
		r.db,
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
	rows, err := core.RawSQL(ctx, r.db, selectDictionaries).Rows()
	if err != nil {
		return nil, fmt.Errorf("словари реестра: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	var out []*reference.Dictionary
	for rows.Next() {
		dict, err := scanDictionary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, dict)
	}
	return out, rows.Err()
}

// DictionaryRevisions читает головы выбранных словарей одним запросом.
func (r *References) DictionaryRevisions(ctx context.Context, codes []string) (map[string]int64, error) {
	rows, err := core.RawSQL(ctx, r.db, selectDictionaryRevisions, codes).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]int64, len(codes))
	for rows.Next() {
		var code string
		var revision int64
		if err := rows.Scan(&code, &revision); err != nil {
			return nil, err
		}
		out[code] = revision
	}
	return out, rows.Err()
}

// SaveDictionary переносит голову журнала и счётчик записей; строка уже заблокирована.
func (r *References) SaveDictionary(ctx context.Context, dict *reference.Dictionary) error {
	state := dict.State()
	if _, err := core.ExecSQL(ctx, r.db, updateDictionary, state.Code, state.Revision, state.Entries); err != nil {
		return fmt.Errorf("словарь %s: %w", state.Code, err)
	}
	if r.wake != nil {
		r.wake(ports.TaxonomySelectionWork, time.Time{})
	}
	return nil
}

func (r *References) dictionary(ctx context.Context, query, code string) (*reference.Dictionary, error) {
	dict, err := scanDictionary(core.RawSQL(ctx, r.db, query, code).Row())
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
		pgtype.NewMap().SQLScanner(&kinds),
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
