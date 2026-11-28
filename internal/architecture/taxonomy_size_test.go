package architecture_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaxonomyFunctionSize(t *testing.T) {
	const maxFileLines = 500
	const maxFunctionLines = 80

	files, err := filepath.Glob("../domain/taxonomy/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("исходники домена таксономии: %v, найдено %d", err, len(files))
	}
	files = append(files, "../application/taxonomy/dictionaries.go", "../application/taxonomy/releases.go")

	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if lines := fset.File(file.Pos()).LineCount(); lines > maxFileLines {
			t.Errorf("%s: %d строк (предел %d)", path, lines, maxFileLines)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			var name string
			switch n := node.(type) {
			case *ast.FuncDecl:
				name = n.Name.Name
			case *ast.FuncLit:
				name = "замыкание"
			default:
				return true
			}
			start := fset.Position(node.Pos())
			if lines := fset.Position(node.End()).Line - start.Line + 1; lines > maxFunctionLines {
				t.Errorf("%s: %s — %d строк (предел %d)", start, name, lines, maxFunctionLines)
			}
			return true
		})
	}
}
