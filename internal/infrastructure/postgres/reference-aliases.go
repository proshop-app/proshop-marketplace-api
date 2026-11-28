package postgres

import (
	"github.com/jackc/pgx/v5"

	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	insertReferenceAlias = `
		INSERT INTO reference.aliases (id, entry_id, dictionary_code, text, key, kind, locale, source, weight)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8, $9)`

	updateReferenceAlias = `
		UPDATE reference.aliases
		SET text = $3,
			key = $4,
			kind = $5,
			locale = NULLIF($6, ''),
			source = $7,
			weight = $8
		WHERE id = $1 AND entry_id = $2`

	deleteReferenceAlias = `
		DELETE FROM reference.aliases
		WHERE id = $1 AND entry_id = $2`

	constraintAliasKey = "aliases_dictionary_key_key"
)

func queueAliasDeletes(batch *pgx.Batch, expected []saveCheck, entry *reference.Entry) []saveCheck {
	for _, alias := range removedAliases(entry) {
		batch.Queue(deleteReferenceAlias, string(alias.ID), string(entry.ID()))
		expected = append(expected, saveCheck{subject: string(alias.ID)})
	}
	return expected
}

func queueAliases(batch *pgx.Batch, expected []saveCheck, e *reference.Entry) []saveCheck {
	s := e.State()
	before := map[ids.UUID]reference.AliasState{}
	for _, alias := range e.Origin().Aliases {
		before[alias.ID] = alias
	}
	for _, alias := range s.Aliases {
		old, existed := before[alias.ID]
		if existed && old == alias {
			continue
		}
		if existed {
			batch.Queue(
				updateReferenceAlias,
				string(alias.ID),
				string(s.ID),
				alias.Text,
				alias.Key,
				string(alias.Kind),
				alias.Locale,
				string(alias.Source),
				alias.Weight,
			)
		} else {
			batch.Queue(
				insertReferenceAlias,
				string(alias.ID),
				string(s.ID),
				s.Dictionary,
				alias.Text,
				alias.Key,
				string(alias.Kind),
				alias.Locale,
				string(alias.Source),
				alias.Weight,
			)
		}
		expected = append(expected, saveCheck{subject: string(alias.ID), key: alias.Key})
	}
	return expected
}

func removedAliases(e *reference.Entry) []reference.AliasState {
	kept := map[ids.UUID]bool{}
	for _, alias := range e.State().Aliases {
		kept[alias.ID] = true
	}
	var removed []reference.AliasState
	for _, alias := range e.Origin().Aliases {
		if !kept[alias.ID] {
			removed = append(removed, alias)
		}
	}
	return removed
}
