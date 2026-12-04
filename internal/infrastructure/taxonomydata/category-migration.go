package taxonomydata

import (
	"fmt"

	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

// categoryMigration делает разрыв кодов явной, проверяемой частью поставки.
type categoryMigration struct {
	FromRelease int64             `json:"fromRelease"`
	ToRelease   int64             `json:"toRelease"`
	Mappings    []categoryMapping `json:"mappings"`
}

// categoryMapping задаёт все допустимые назначения; split требует разбора карточки.
type categoryMapping struct {
	From   string   `json:"from"`
	To     []string `json:"to"`
	Action string   `json:"action"`
	Reason string   `json:"reason"`
}

func validateCategoryMigration(migration categoryMigration, previous, next []taxonomy.Category) error {
	if migration.FromRelease < 1 || migration.ToRelease <= migration.FromRelease || len(migration.Mappings) == 0 {
		return fmt.Errorf("%w: неверные версии миграции категорий", ErrInvalidBundle)
	}
	sources := map[string]bool{}
	collectMigrationNodes(previous, sources)
	targets := map[string]bool{}
	collectMigrationNodes(next, targets)
	remainingLeaves := 0
	for _, leaf := range sources {
		if leaf {
			remainingLeaves++
		}
	}
	for _, mapping := range migration.Mappings {
		leaf, exists := sources[mapping.From]
		if !exists || mapping.Reason == "" {
			return fmt.Errorf("%w: неверная исходная категория миграции %s", ErrInvalidBundle, mapping.From)
		}
		delete(sources, mapping.From)
		if !leaf {
			if _, retained := targets[mapping.From]; retained || mapping.Action != "deleted" || len(mapping.To) != 0 {
				return fmt.Errorf("%w: неверное удаление группы %s", ErrInvalidBundle, mapping.From)
			}
			continue
		}
		remainingLeaves--
		if err := validateLeafMapping(mapping, targets); err != nil {
			return err
		}
	}
	if remainingLeaves != 0 {
		return fmt.Errorf("%w: не покрыты %d исходных листьев миграции", ErrInvalidBundle, remainingLeaves)
	}

	return nil
}

func validateLeafMapping(mapping categoryMapping, targets map[string]bool) error {
	valid := mapping.Action == "unchanged" && len(mapping.To) == 1 && mapping.To[0] == mapping.From ||
		(mapping.Action == "merge" || mapping.Action == "renamed") && len(mapping.To) == 1 ||
		mapping.Action == "split" && len(mapping.To) > 1 || mapping.Action == "deleted" && len(mapping.To) == 0
	if !valid {
		return fmt.Errorf("%w: неверный вид переноса %s", ErrInvalidBundle, mapping.From)
	}
	seen := map[string]bool{}
	for _, id := range mapping.To {
		if !targets[id] || seen[id] {
			return fmt.Errorf("%w: неверный адресат переноса %s", ErrInvalidBundle, id)
		}
		seen[id] = true
	}
	return nil
}

func collectMigrationNodes(categories []taxonomy.Category, nodes map[string]bool) {
	for _, category := range categories {
		nodes[category.ID] = len(category.Children) == 0
		collectMigrationNodes(category.Children, nodes)
	}
}
