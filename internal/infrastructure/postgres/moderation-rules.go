package postgres

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
)

const (
	readModerationRules   = `SELECT revision FROM moderation_rules WHERE id = 1 FOR SHARE`
	lockModerationRules   = `SELECT revision FROM moderation_rules WHERE id = 1 FOR UPDATE`
	bumpModerationRules   = `UPDATE moderation_rules SET revision = revision + 1 WHERE id = 1`
	listModerationPhrases = `SELECT key, text, operator_id, operator_name, created_at
 FROM moderation_stop_phrases ORDER BY created_at, key`
)

// ModerationRules сериализует правки словаря общей строкой ревизии.
type ModerationRules struct {
	connection moderationRulesSQL
	snapshot   snapshotReader[moderation.Rules]
}

func newModerationRules(
	connection moderationRulesSQL,
	shared *snapshot[moderation.Rules],
	afterCommit func(func()),
) *ModerationRules {
	return &ModerationRules{
		connection: connection,
		snapshot: snapshotReader[moderation.Rules]{
			shared:      shared,
			afterCommit: afterCommit,
		},
	}
}

// Current согласует список фраз с ревизией правил.
func (r *ModerationRules) Current(ctx context.Context) (moderation.Rules, error) {
	revision, err := r.connection.ReadInt64(ctx, readModerationRules)
	if err != nil {
		return moderation.Rules{}, err
	}

	return r.snapshot.current(revision, func() (moderation.Rules, error) { return r.load(ctx, revision) })
}

func (r *ModerationRules) load(ctx context.Context, revision int64) (moderation.Rules, error) {
	rules := moderation.Rules{Revision: revision, Phrases: []moderation.StopPhrase{}}
	err := r.connection.QueryNative(ctx, listModerationPhrases, nil, func(rows core.Rows) error {
		for rows.Next() {
			var phrase moderation.StopPhrase
			err := rows.Scan(&phrase.Key, &phrase.Text, &phrase.Operator.ID, &phrase.Operator.Name, &phrase.CreatedAt)
			if err != nil {
				return err
			}
			rules.Phrases = append(rules.Phrases, phrase)
		}
		return nil
	})
	return rules, err
}
