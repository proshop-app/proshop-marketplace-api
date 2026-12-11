package architecture_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const applicationImports = module + "/internal/application/"

// TestApplicationModuleBoundaries проверяет прямые зависимости рабочих пакетов.
func TestApplicationModuleBoundaries(t *testing.T) {
	root := filepath.Join("..", "application")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		source, _, _ := strings.Cut(filepath.ToSlash(relative), "/")
		files := token.NewFileSet()
		file, err := parser.ParseFile(files, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			imported, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			target, ok := strings.CutPrefix(imported, applicationImports)
			if ok && !allowedApplicationImport(source, target, filepath.ToSlash(relative)) {
				t.Errorf("%s: зависимость %s → %s проходит мимо порта", files.Position(spec.Pos()), source, target)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func allowedApplicationImport(source, target, file string) bool {
	if source == target || target == "ports" {
		return true
	}

	// Исполнитель outbox зависит от контекстов только через переданные обработчики.
	if target == "taskexecutor" {
		return source == "checkout" || source == "moneyrefund"
	}
	if target == "offerview" {
		return source == "buyer" || source == "cart" || source == "catalog" || source == "promotion"
	}
	if target == "pricing" {
		return source == "cart" || source == "checkout"
	}

	// Точки входа сохраняются для файлов из соседних заданий.
	return target == "catalog" && (file == "promotion/storefront.go" || file == "fake/buyer-features.go")
}
