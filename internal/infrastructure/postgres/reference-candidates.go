package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"

	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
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
	result, err := readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: selectCandidates, args: []any{dictionary, key, likePrefix(key), limit}},
		func(rows core.Rows) ([]reference.Candidate, error) {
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
			return out, nil
		},
	)
	if err != nil {
		return result, fmt.Errorf("кандидаты %s: %w", dictionary, err)
	}
	return result, nil
}

// CandidateCounts агрегирует только изменившиеся словари одной пачкой, включая нулевые очереди.
func (r *References) CandidateCounts(ctx context.Context, codes []string) (map[string]int64, error) {
	result := map[string]int64{}
	if len(codes) == 0 {
		return result, nil
	}
	return readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: candidateCounts, args: []any{codes}},
		func(rows core.Rows) (map[string]int64, error) {
			for rows.Next() {
				var code string
				var count int64
				if err := rows.Scan(&code, &count); err != nil {
					return nil, err
				}
				result[code] = count
			}
			return result, nil
		},
	)
}

// likePrefix — шаблон LIKE «начинается с ключа»: спецсимволы ключа экранируются.
func likePrefix(key string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(key) + "%"
}
