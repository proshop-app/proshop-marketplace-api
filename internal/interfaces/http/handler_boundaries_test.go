package http

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

type scenarioCall struct {
	name string
	pos  token.Pos
}

// TestHTTPHandlerBoundaries не даёт вернуть расчёты и координацию приложения в транспорт.
func TestHTTPHandlerBoundaries(t *testing.T) {
	sources := httpSources(t)
	files := token.NewFileSet()
	for _, source := range sources {
		if strings.HasSuffix(source, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(files, source, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if lines := files.Position(file.End()).Line; lines > 500 {
			t.Errorf("%s: %d строк, предел 500", source, lines)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if ok && fn.Body != nil {
				checkHTTPFunction(t, files, fn)
			}
		}
	}
}

func checkHTTPFunction(t *testing.T, files *token.FileSet, fn *ast.FuncDecl) {
	t.Helper()
	start, end := files.Position(fn.Pos()), files.Position(fn.End())
	if size := end.Line - start.Line + 1; size > 80 {
		t.Errorf("%s: %s занимает %d строк, предел 80", start, fn.Name.Name, size)
	}
	var scenarios []scenarioCall
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		method, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if forbiddenHandlerCall(method.Sel.Name) {
			t.Errorf("%s: %s должен выполняться в приложении или домене", files.Position(call.Pos()), method.Sel.Name)
		}
		if isScenarioCall(fn, method) {
			scenarios = append(scenarios, scenarioCall{name: method.Sel.Name, pos: call.Pos()})
		}
		return true
	})
	for _, call := range scenarios[min(1, len(scenarios)):] {
		t.Errorf(
			"%s: %s уже вызывает сценарий %s перед %s",
			files.Position(call.pos),
			fn.Name.Name,
			scenarios[0].name,
			call.name,
		)
	}
}

func isScenarioCall(fn *ast.FuncDecl, method *ast.SelectorExpr) bool {
	if fn.Recv == nil || len(fn.Recv.List[0].Names) == 0 || !ast.IsExported(method.Sel.Name) {
		return false
	}
	receiverType := fn.Recv.List[0].Type
	if pointer, ok := receiverType.(*ast.StarExpr); ok {
		receiverType = pointer.X
	}
	typeName, ok := receiverType.(*ast.Ident)
	if !ok || !strings.HasSuffix(typeName.Name, "Handlers") {
		return false
	}
	dependency, ok := method.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	receiver, ok := dependency.X.(*ast.Ident)
	if !ok || receiver.Name != fn.Recv.List[0].Names[0].Name {
		return false
	}
	// Приборы транспорта обслуживают сам HTTP-запрос.
	switch dependency.Sel.Name {
	case "resolves", "search", "metrics":
		return false
	default:
		return true
	}
}

func forbiddenHandlerCall(name string) bool {
	switch name {
	case "Do", "MulRatio", "Sub", "LineAmount", "DiscountedAmount", "PriceBreakdown":
		return true
	case "PaymentAmount", "PopulateSellers":
		return true
	default:
		return false
	}
}

func httpSources(t *testing.T) []string {
	t.Helper()
	var sources []string
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() && strings.HasSuffix(path, ".go") {
			sources = append(sources, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return sources
}
