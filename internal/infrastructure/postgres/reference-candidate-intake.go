package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"

	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	selectCandidateReceipts = `
		SELECT request_id, key, entry_id
		FROM reference.candidate_receipts
		WHERE tenant_id = $1 AND request_id = ANY($2::text[])`

	insertCandidateReceipts = `
		INSERT INTO reference.candidate_receipts (tenant_id, request_id, key, entry_id)
		SELECT $1, request_id, key, entry_id
		FROM jsonb_to_recordset($2::jsonb) AS r(request_id text, key text, entry_id uuid)
		ON CONFLICT (tenant_id, request_id) DO NOTHING`

	insertReferenceCandidates = `
		WITH input AS MATERIALIZED (
			SELECT state, occurrences, revision, version, updated_at
			FROM jsonb_to_recordset($1::jsonb) AS r(
				state jsonb, occurrences bigint, revision bigint, version bigint, updated_at timestamptz)
		), entries AS (
			INSERT INTO reference.entries (
				id, dictionary_code, canonical_name, canonical_key, status, source,
				metadata, occurrences, revision, version, created_at, updated_at
			)
			SELECT (state->>'id')::uuid, state->>'dictionary', state->>'canonicalName',
				state->>'canonicalKey', 'candidate', state->>'source', state->'metadata',
				occurrences, revision, version, (state->>'createdAt')::timestamptz, updated_at
			FROM input
			ON CONFLICT (id) DO NOTHING
			RETURNING id, dictionary_code
		), aliases AS (
			INSERT INTO reference.aliases (id, entry_id, dictionary_code, text, key, kind, source, locale, weight)
			SELECT (a->>'id')::uuid, e.id, e.dictionary_code, a->>'text', a->>'key', a->>'kind', a->>'source',
				a->>'locale', (a->>'weight')::smallint
			FROM input i JOIN entries e ON e.id = (i.state->>'id')::uuid
			CROSS JOIN LATERAL jsonb_array_elements(i.state->'aliases') AS a
			ON CONFLICT ON CONSTRAINT aliases_dictionary_key_key DO NOTHING
			RETURNING id
		)
		SELECT (SELECT count(*) FROM entries), (SELECT count(*) FROM aliases)`
)

type candidateInsert struct {
	State       reference.EntryState `json:"state"`
	Occurrences int64                `json:"occurrences"`
	Revision    int64                `json:"revision"`
	Version     int64                `json:"version"`
	UpdatedAt   time.Time            `json:"updated_at"`
}

// CandidateReceipts читает результаты ранее принятых заявок магазина.
func (r *References) CandidateReceipts(
	ctx context.Context, tenant ids.TenantID, requestIDs []string,
) (map[string]reference.CandidateReceipt, error) {
	return readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: selectCandidateReceipts, args: []any{tenant, requestIDs}},
		func(rows core.Rows) (map[string]reference.CandidateReceipt, error) {
			receipts := make(map[string]reference.CandidateReceipt, len(requestIDs))
			for rows.Next() {
				var item reference.CandidateReceipt
				if err := rows.Scan(&item.RequestID, &item.Key, &item.EntryID); err != nil {
					return nil, err
				}
				receipts[item.RequestID] = item
			}
			return receipts, nil
		},
	)
}

// SaveCandidateReceipts записывает выдаваемые магазину квитанции одной командой.
func (r *References) SaveCandidateReceipts(
	ctx context.Context, tenant ids.TenantID, receipts []reference.CandidateReceipt,
) error {
	encoded, err := json.Marshal(receipts)
	if err != nil {
		return err
	}
	count, err := r.connection.ExecNative(ctx, insertCandidateReceipts, tenant, string(encoded))
	if err == nil && count != int64(len(receipts)) {
		return reference.ErrCandidateRequestConflict
	}
	return err
}

// InsertCandidates условно вставляет записи и их варианты одной командой.
func (r *References) InsertCandidates(ctx context.Context, entries []*reference.Entry) error {
	batch := make([]candidateInsert, 0, len(entries))
	aliases := 0
	for _, entry := range entries {
		state := entry.State()
		batch = append(batch, candidateInsert{
			State:       state,
			Occurrences: state.Occurrences,
			Revision:    state.Revision,
			Version:     state.Version,
			UpdatedAt:   state.UpdatedAt,
		})
		aliases += len(state.Aliases)
	}
	encoded, err := json.Marshal(batch)
	if err != nil {
		return err
	}
	var insertedEntries, insertedAliases int
	args := []any{string(encoded)}
	err = r.connection.ScanNative(ctx, insertReferenceCandidates, args, &insertedEntries, &insertedAliases)
	if err != nil {
		return err
	}
	// Обычные конкуренты видят победителя под блокировкой словаря. Если ключ
	// заняли в обход неё, откатываем всю пачку вместе с журналом и квитанциями.
	if insertedEntries != len(entries) {
		return reference.ErrEntryChanged
	}
	if insertedAliases != aliases {
		return reference.ErrKeyTaken
	}
	for _, entry := range entries {
		entry.MarkSaved()
	}
	return nil
}
