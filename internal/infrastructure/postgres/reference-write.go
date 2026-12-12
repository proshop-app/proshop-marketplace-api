package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
)

const (
	insertReferenceEntry = `
		INSERT INTO reference.entries (
			id, dictionary_code, canonical_name, canonical_key, status, merged_into, source,
			metadata, occurrences, revision, version, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`

	updateReferenceEntry = `
		UPDATE reference.entries
		SET canonical_name = $4,
			canonical_key = $5,
			status = $6,
			merged_into = $7,
			source = $8,
			metadata = $9,
			occurrences = $10,
			revision = $11,
			version = $12,
			updated_at = $13
		WHERE id = $1 AND status = $2 AND version = $3`

	deleteReferenceEntry = `
		DELETE FROM reference.entries
		WHERE id = $1 AND status = $2 AND version = $3`
)

// saveCheck — чего ждать от оператора пачки сохранения.
type saveCheck struct {
	subject string
	// conditional — ноль строк значит, что запись изменили параллельно.
	conditional bool
	// insert — нарушение уникальности строки записи значит то же.
	insert bool
	// key — ключ варианта: нарушение уникальности значит занятое написание.
	key string
}

// Save пишет изменение одной пачкой операторов: удаления записей, затем
// удалённые варианты всех записей, затем строки записей и новые варианты.
// Порядок важен: объединение переносит вариант с тем же id и ключом от одной
// записи к другой. Пачка — один круг до базы на изменение, будь в нём одна
// запись или пачка поставки.
func (r *References) Save(ctx context.Context, saved, deleted []*reference.Entry) error {
	batch := &pgx.Batch{}
	expected := queueReferenceWrite(batch, saved, deleted)
	if len(expected) == 0 {
		return nil
	}
	err := r.connection.SendBatchNative(ctx, batch, func(results pgx.BatchResults) error {
		for _, check := range expected {
			tag, err := results.Exec()
			if err == nil && check.conditional && tag.RowsAffected() == 0 {
				err = reference.ErrEntryChanged
			}
			if err != nil {
				return check.failure(err)
			}
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("записи реестра: %w", err)
	}
	for _, e := range saved {
		e.MarkSaved()
	}
	return nil
}

func queueReferenceWrite(batch *pgx.Batch, saved, deleted []*reference.Entry) []saveCheck {
	var expected []saveCheck
	for _, entry := range deleted {
		origin := entry.Origin()
		batch.Queue(deleteReferenceEntry, string(entry.ID()), string(origin.Status), origin.Version)
		expected = append(expected, saveCheck{subject: string(entry.ID()), conditional: true})
	}
	for _, entry := range saved {
		expected = queueAliasDeletes(batch, expected, entry)
	}
	for _, entry := range saved {
		expected = append(expected, queueEntry(batch, entry))
	}
	for _, entry := range saved {
		expected = queueAliases(batch, expected, entry)
	}
	return expected
}

// failure переводит ошибку оператора пачки в ошибку домена.
func (c saveCheck) failure(err error) error {
	switch {
	case errors.Is(err, reference.ErrEntryChanged):
		return err
	case c.key != "" && core.IsUnique(err, constraintAliasKey):
		message := "написание «" + c.key + "» уже принадлежит другой записи"
		return reference.ErrKeyTaken.WithMessage(message).Wrap(err)
	case c.insert && core.IsUnique(err, ""):
		return reference.ErrEntryChanged.Wrap(err)
	default:
		return fmt.Errorf("реестр, %s: %w", c.subject, err)
	}
}

func queueEntry(batch *pgx.Batch, e *reference.Entry) saveCheck {
	s := e.State()
	var merged any
	if s.MergedInto != "" {
		merged = string(s.MergedInto)
	}
	if e.IsNew() {
		batch.Queue(
			insertReferenceEntry,
			string(s.ID),
			s.Dictionary,
			s.CanonicalName,
			s.CanonicalKey,
			string(s.Status),
			merged,
			string(s.Source),
			string(s.Metadata),
			s.Occurrences,
			s.Revision,
			s.Version,
			s.CreatedAt,
			s.UpdatedAt,
		)
		return saveCheck{subject: string(s.ID), insert: true}
	}
	origin := e.Origin()
	batch.Queue(
		updateReferenceEntry,
		string(s.ID),
		string(origin.Status),
		origin.Version,
		s.CanonicalName,
		s.CanonicalKey,
		string(s.Status),
		merged,
		string(s.Source),
		string(s.Metadata),
		s.Occurrences,
		s.Revision,
		s.Version,
		s.UpdatedAt,
	)
	return saveCheck{subject: string(s.ID), conditional: true}
}
