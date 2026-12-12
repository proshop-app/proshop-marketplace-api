package architecture_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

type goSource struct {
	pkg  string
	name string
	fset *token.FileSet
	file *ast.File
}

func productionSources(t *testing.T) []goSource {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	var sources []goSource
	for _, filename := range goFiles(t) {
		if strings.HasSuffix(filename, "_test.go") {
			continue
		}
		relative, err := filepath.Rel(root, filename)
		if err != nil {
			t.Fatal(err)
		}
		sources = append(sources, parseSource(t, filepath.ToSlash(relative), nil))
	}
	if len(sources) == 0 {
		t.Fatal("не найдены рабочие исходники")
	}
	return sources
}

func parseSource(t *testing.T, name string, text any) goSource {
	t.Helper()
	fset := token.NewFileSet()
	filename := name
	if text == nil {
		filename = filepath.Join("../..", filepath.FromSlash(name))
	}
	file, err := parser.ParseFile(fset, filename, text, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	return goSource{pkg: path.Dir(name), name: name, fset: fset, file: file}
}

func receiverName(fn *ast.FuncDecl) string {
	if fn.Recv == nil {
		return ""
	}
	receiver := fn.Recv.List[0].Type
	if star, ok := receiver.(*ast.StarExpr); ok {
		receiver = star.X
	}
	switch indices := receiver.(type) {
	case *ast.IndexExpr:
		receiver = indices.X
	case *ast.IndexListExpr:
		receiver = indices.X
	}
	if ident, ok := receiver.(*ast.Ident); ok {
		return ident.Name
	}
	return ""
}

func expressionName(expr ast.Expr) string {
	switch expr := expr.(type) {
	case *ast.Ident:
		return expr.Name
	case *ast.SelectorExpr:
		return expr.Sel.Name
	case *ast.IndexExpr:
		return expressionName(expr.X)
	case *ast.IndexListExpr:
		return expressionName(expr.X)
	default:
		return ""
	}
}
