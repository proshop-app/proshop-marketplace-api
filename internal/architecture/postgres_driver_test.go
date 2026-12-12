package architecture_test

import (
	"strings"
	"testing"
)

func gormImports(sources []goSource) debt {
	result := make(debt)
	for _, source := range sources {
		for _, spec := range source.file.Imports {
			path := strings.Trim(spec.Path.Value, "\"")
			if strings.HasPrefix(path, "gorm.io/") {
				result[source.name+" "+path]++
			}
		}
	}
	return result
}

// TestGORMImportDebt запрещает возвращать GORM в уже переведённые на pgx файлы.
func TestGORMImportDebt(t *testing.T) {
	requireDebt(t, "gorm-imports", gormImports(productionSources(t)))
}

// TestGORMImportGuard проверяет обнаружение зависимости независимо от имени импорта.
func TestGORMImportGuard(t *testing.T) {
	const filename = "internal/infrastructure/postgres/core/example.go"
	source := parseSource(t, filename, `package example
import adapter "gorm.io/driver/postgres"
import "github.com/jackc/pgx/v5"
`)
	current := gormImports([]goSource{source})
	if len(current) != 1 || current[filename+" gorm.io/driver/postgres"] != 1 {
		t.Fatalf("импорты GORM: %v", current)
	}
}
