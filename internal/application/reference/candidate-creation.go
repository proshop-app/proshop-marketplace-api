package reference

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (s *Service) createCandidates(
	ctx context.Context,
	code string,
	scope taxonomy.CandidateScope,
	items []ports.AttributeValue,
) (int, error) {
	if len(items) == 0 {
		return 0, nil
	}
	keys := make([]string, len(items))
	for i, item := range items {
		keys[i] = reference.Key(item.Value)
	}
	var created int
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		target, occupied, err := lockCandidateKeys(ctx, tx.Reference(), code, scope.Dictionaries, keys)
		if err != nil {
			return err
		}
		if target == nil || target.State().Kind != reference.KindOpen {
			return nil
		}
		_, err = s.mutateLockedDictionary(ctx, tx, target, func(ctx context.Context, m *session) error {
			draft, primary, count, err := s.buildCandidateDraft(m, scope, items, keys, occupied)
			if err != nil {
				return err
			}
			created = count
			meta := reference.Meta{Source: reference.SourceCatalog}
			return m.recordCandidates(ctx, draft, primary, meta)
		})
		return err
	})
	if err != nil {
		return 0, err
	}
	return created, nil
}

func lockCandidateKeys(
	ctx context.Context,
	repo reference.Repository,
	code string,
	dictionaries, keys []string,
) (*reference.Dictionary, map[string]bool, error) {
	// Общий порядок блокировок защищает проверку всего набора от гонок и взаимных блокировок.
	sources := slices.Clone(dictionaries)
	slices.Sort(sources)
	occupied := map[string]bool{}
	var target *reference.Dictionary
	for _, source := range sources {
		dict, err := repo.LockDictionary(ctx, source)
		if err != nil {
			return nil, nil, err
		}
		if err := dict.CheckNormalizer(); err != nil {
			return nil, nil, err
		}
		if source == code {
			target = dict
		}
		owners, err := repo.KeyOwners(ctx, source, keys)
		if err != nil {
			return nil, nil, err
		}
		for key := range owners {
			occupied[key] = true
		}
	}
	return target, occupied, nil
}

func (s *Service) buildCandidateDraft(
	m *session,
	scope taxonomy.CandidateScope,
	items []ports.AttributeValue,
	keys []string,
	occupied map[string]bool,
) (*reference.Draft, ids.UUID, int, error) {
	code := m.dict.Code()
	draft := reference.NewDraft(code)
	var primary ids.UUID
	var count int
	for i, item := range items {
		key := keys[i]
		if occupied[key] || !reference.CanonicalLanguageAllowed(code, item.Value) {
			continue
		}
		metadata, err := json.Marshal(candidateMetadata{Catalog: catalogObservation{
			Attribute:  scope.Attribute,
			Categories: append([]string{}, scope.Categories...),
			Documents:  item.Documents,
			Sellers:    item.Sellers,
			ObservedAt: m.now.UTC().Format(time.RFC3339),
		}})
		if err != nil {
			return nil, "", 0, err
		}
		entry, err := s.newCandidate(m, item.Value, reference.SourceCatalog, item.Documents, metadata)
		if err != nil {
			return nil, "", 0, err
		}
		draft.Track(entry)
		if primary == "" {
			primary = entry.ID()
		}
		occupied[key] = true
		count++
	}
	return draft, primary, count, nil
}

func (s *Service) newCandidate(
	m *session, name string, source reference.Source, occurrences int64, metadata json.RawMessage,
) (*reference.Entry, error) {
	input := reference.NewEntryInput{
		ID:               s.ids.NewUUID(),
		CanonicalAliasID: s.ids.NewUUID(),
		Name:             name,
		Status:           reference.StatusCandidate,
		Source:           source,
		Occurrences:      occurrences,
		Metadata:         metadata,
	}
	return reference.NewEntry(m.dict, input, m.now)
}

func (m *session) recordCandidates(
	ctx context.Context, draft *reference.Draft, primary ids.UUID, meta reference.Meta,
) error {
	_, err := m.recordChange(ctx, draft, reference.ChangeCreated, primary, meta, 0, true)
	return err
}
