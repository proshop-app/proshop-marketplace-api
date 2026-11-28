package postgres

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

func TestReferenceWriteBoundaries(t *testing.T) {
	responsibilities := map[string]string{
		"CreateDictionary":    "словари",
		"LockDictionary":      "словари",
		"Dictionary":          "словари",
		"Dictionaries":        "словари",
		"DictionaryRevisions": "словари",
		"SaveDictionary":      "словари",
		"Entry":               "чтение записей",
		"Entries":             "чтение записей",
		"AllEntries":          "чтение записей",
		"ConfirmedEntries":    "чтение записей",
		"List":                "чтение записей",
		"MergedInto":          "чтение записей",
		"EntryByAlias":        "чтение записей",
		"KeyOwners":           "чтение записей",
		"CountStatus":         "чтение записей",
		"Candidates":          "кандидаты",
		"CandidateCounts":     "кандидаты",
		"Save":                "пакетная запись",
		"queueEntry":          "пакетная запись",
		"queueAliases":        "изменения алиасов",
		"removedAliases":      "изменения алиасов",
	}
	files, err := filepath.Glob("reference*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		var first string
		for _, function := range referenceFunctions(t, name) {
			responsibility, ok := responsibilities[function]
			if !ok {
				continue
			}
			delete(responsibilities, function)
			if first == "" {
				first = responsibility
			}
			if first != responsibility {
				t.Errorf("%s смешивает обязанности «%s» и «%s» (%s)", name, first, responsibility, function)
			}
		}
	}
	for function := range responsibilities {
		t.Errorf("не найдена функция справочника %s", function)
	}
}

func referenceFunctions(t *testing.T, name string) []string {
	t.Helper()

	positions := token.NewFileSet()
	file, err := parser.ParseFile(positions, name, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if lines := positions.File(file.Pos()).LineCount(); lines > 500 {
		t.Errorf("%s: %d строк при пределе 500", name, lines)
	}
	var functions []string
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok {
			continue
		}
		lines := positions.Position(function.End()).Line - positions.Position(function.Pos()).Line + 1
		if lines > 80 {
			t.Errorf("%s, %s: %d строк при пределе 80", name, function.Name.Name, lines)
		}
		functions = append(functions, function.Name.Name)
	}
	return functions
}
