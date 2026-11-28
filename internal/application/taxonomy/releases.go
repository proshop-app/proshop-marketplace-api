package taxonomy

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

// Apply публикует готовую поставку вместе с историей и задачами перепроверки товаров.
func (s *Service) Apply(ctx context.Context, release taxonomy.Release) (taxonomy.ReleaseResult, error) {
	return s.changeRelease(ctx, release, false)
}

// Rollback восстанавливает предыдущие данные новой монотонной версией.
func (s *Service) Rollback(ctx context.Context, release taxonomy.Release) (taxonomy.ReleaseResult, error) {
	return s.changeRelease(ctx, release, true)
}

func (s *Service) changeRelease(
	ctx context.Context,
	release taxonomy.Release,
	rollback bool,
) (taxonomy.ReleaseResult, error) {
	var result taxonomy.ReleaseResult
	if err := taxonomy.ValidateRelease(release); err != nil {
		return result, err
	}
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		repository := tx.Taxonomy()
		if err := repository.Lock(ctx); err != nil {
			return err
		}
		current, err := repository.Current(ctx)
		if err != nil {
			return err
		}
		latest, err := repository.LatestRelease(ctx)
		if err != nil {
			return err
		}
		var state *taxonomy.ReleaseState
		if latest != nil {
			state = &latest.ReleaseState
		}
		result = taxonomy.ReleaseResult{
			Release:         release.Version,
			SnapshotVersion: current.Version,
			RolledBack:      rollback,
		}
		plan := taxonomy.PlanRelease
		if rollback {
			plan = taxonomy.PlanTaxonomyRollback
		}
		changed, err := plan(current, state, release)
		if err != nil || !changed {
			return err
		}
		next, err := prepareRelease(ctx, tx, release, current, latest, rollback)
		if err != nil {
			return err
		}
		if err := publishRelease(ctx, repository, release, current, next, rollback); err != nil {
			return err
		}
		result.SnapshotVersion = next.Version
		result.Changed = true
		return nil
	})
	return result, err
}

func prepareRelease(
	ctx context.Context,
	tx ports.Tx,
	release taxonomy.Release,
	current taxonomy.Definition,
	latest *taxonomy.ReleaseRecord,
	rollback bool,
) (taxonomy.Definition, error) {
	next := release.Definition()
	if release.DictionaryBindings == nil {
		next.DictionaryBindings = current.DictionaryBindings
	}
	if rollback {
		next = latest.Previous
		if len(next.Schemas) == 0 {
			return taxonomy.Definition{}, taxonomy.ErrConflict.WithMessage("откат к старому формату снимка запрещён")
		}
	}
	next.Version = current.Version + 1
	if err := next.Validate(); err != nil {
		return taxonomy.Definition{}, err
	}
	if next.FacetKeys == nil {
		compiled, err := next.CompileFacets(false)
		if err != nil {
			return taxonomy.Definition{}, err
		}
		next = compiled
	}
	if !rollback {
		if err := resolveDictionaries(ctx, tx.Reference(), &next); err != nil {
			return taxonomy.Definition{}, err
		}
	}
	checkEvolution := next.CheckEvolution
	if release.ReplaceCategories && !rollback {
		checkEvolution = next.CheckCategoryReplacementEvolution
	}
	if rollback {
		checkEvolution = next.CheckRollbackEvolution
	}
	if err := checkEvolution(current); err != nil {
		return taxonomy.Definition{}, err
	}
	return next, nil
}

func publishRelease(
	ctx context.Context,
	repository taxonomy.Repository,
	release taxonomy.Release,
	current taxonomy.Definition,
	next taxonomy.Definition,
	rollback bool,
) error {
	if err := repository.Save(ctx, next, current.Version); err != nil {
		return err
	}
	var err error
	if rollback {
		err = repository.MarkRollback(ctx, release.Version, next.Version)
	} else {
		err = repository.RecordRelease(ctx, release, next.Version, current)
	}
	if err != nil {
		return err
	}
	categories := taxonomy.AffectedCategories(current, next)
	return repository.QueueRevalidation(ctx, next.Version, categories)
}
