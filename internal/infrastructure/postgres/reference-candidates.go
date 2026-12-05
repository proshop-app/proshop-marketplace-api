package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	selectConfirmedReferenceKeys = `
		SELECT a.key FROM reference.aliases a
		JOIN reference.entries e ON e.id = a.entry_id
		WHERE a.dictionary_code = $1 AND a.key = ANY($2::text[])
			AND a.status = 'active' AND e.status = 'confirmed'`

	candidateCounts = `SELECT requested.code, count(e.id) FROM unnest($1::text[]) requested(code)
        LEFT JOIN reference.entries e ON e.dictionary_code = requested.code AND e.status = 'candidate'
        GROUP BY requested.code`

	// selectCandidates — лучший вариант каждой записи: сначала совпадение по
	// префиксу, затем похожесть по триграммам (оператор % с порогом pg_trgm).
	selectCandidates = `
		SELECT id, canonical_name, key, status, prefix, score
		FROM (
			SELECT DISTINCT ON (e.id)
				e.id, e.canonical_name, a.key, e.status,
				a.key LIKE $3 ESCAPE '\' AS prefix,
				similarity(a.key, $2) AS score
			FROM reference.aliases a
			JOIN reference.entries e ON e.id = a.entry_id
			WHERE a.dictionary_code = $1
				AND e.status IN ('candidate', 'confirmed')
				AND (a.key LIKE $3 ESCAPE '\' OR a.key % $2)
			ORDER BY e.id, prefix DESC, score DESC, a.key
		) best
		ORDER BY prefix DESC, score DESC, key
		LIMIT $4`
)

// Candidates — нечёткие совпадения по префиксу и триграммам.
func (r *References) Candidates(
	ctx context.Context,
	dictionary, key string,
	limit int,
) ([]reference.Candidate, error) {
	rows, err := rawSQL(ctx, r.db, selectCandidates, dictionary, key, likePrefix(key), limit).Rows()
	if err != nil {
		return nil, fmt.Errorf("кандидаты %s: %w", dictionary, err)
	}
	defer func() {
		_ = rows.Close()
	}()
	var out []reference.Candidate
	for rows.Next() {
		var (
			candidate reference.Candidate
			id        string
			status    string
			score     float32
		)
		err := rows.Scan(&id, &candidate.Canonical, &candidate.AliasKey, &status, &candidate.Prefix, &score)
		if err != nil {
			return nil, err
		}
		candidate.EntryID, candidate.Status = ids.UUID(id), reference.Status(status)
		candidate.Similarity = float64(score)
		out = append(out, candidate)
	}
	return out, rows.Err()
}

// CandidateCounts агрегирует только изменившиеся словари одной пачкой, включая нулевые очереди.
func (r *References) CandidateCounts(ctx context.Context, codes []string) (map[string]int64, error) {
	result := map[string]int64{}
	if len(codes) == 0 {
		return result, nil
	}
	rows, err := rawSQL(ctx, r.db, candidateCounts, codes).Rows()
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = rows.Close()
	}()
	for rows.Next() {
		var code string
		var count int64
		if err := rows.Scan(&code, &count); err != nil {
			return nil, err
		}
		result[code] = count
	}
	return result, rows.Err()
}

// likePrefix — шаблон LIKE «начинается с ключа»: спецсимволы ключа экранируются.
func likePrefix(key string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(key) + "%"
}

// ConfirmedKeys отбирает действующие написания подтверждённых записей.
func (r *References) ConfirmedKeys(ctx context.Context, dictionary string, keys []string) (map[string]bool, error) {
	rows, err := rawSQL(ctx, r.db, selectConfirmedReferenceKeys, dictionary, keys).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := make(map[string]bool, len(keys))
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		result[key] = true
	}
	return result, rows.Err()
}
