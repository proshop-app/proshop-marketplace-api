package architecture_test

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

type callRule func(goSource, *ast.CallExpr) (string, error)

func callDebt(sources []goSource, prefix string, rule callRule) (debt, error) {
	result := make(debt)
	for _, source := range sources {
		if strings.HasPrefix(source.pkg+"/", prefix) {
			if err := collectCallDebt(result, source, rule); err != nil {
				return nil, err
			}
		}
	}
	return result, nil
}

func collectCallDebt(result debt, source goSource, rule callRule) error {
	var inspectionErr error
	walkFunctions(source, func(fn functionSource) {
		ast.Inspect(fn.node, func(node ast.Node) bool {
			if node != fn.node {
				if _, nested := node.(*ast.FuncLit); nested {
					return false
				}
			}
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return inspectionErr == nil
			}
			key, err := rule(source, call)
			if err != nil {
				inspectionErr = err
				return false
			}
			if key != "" {
				result[fn.key+" "+key]++
			}
			return true
		})
	})
	return inspectionErr
}

func expressionKey(source goSource, label string, expr ast.Expr) (string, error) {
	var text bytes.Buffer
	if err := format.Node(&text, source.fset, expr); err != nil {
		return "", fmt.Errorf("%s: ключ вызова: %w", source.name, err)
	}
	return label + " " + strings.Join(strings.Fields(text.String()), " "), nil
}

func repositorySQL(source goSource, call *ast.CallExpr) (string, error) {
	pos := sqlArgument(source, call.Fun)
	if packageWithin(source.pkg, postgresPath+"pgtest") || pos < 0 || pos >= len(call.Args) {
		return "", nil
	}
	query := ast.Unparen(call.Args[pos])
	if !inlineSQL(query) {
		return "", nil
	}
	label := expressionName(call.Fun)
	// Сохраняем историю долга после переноса оболочки SQL в core.
	switch label {
	case "RawSQL":
		label = "rawSQL"
	case "ExecSQL":
		label = "execSQL"
	}
	return expressionKey(source, label, query)
}

func sqlArgument(source goSource, fn ast.Expr) int {
	switch fn := fn.(type) {
	case *ast.Ident:
		switch fn.Name {
		case "execSQL", "rawSQL":
			return 2
		}
	case *ast.SelectorExpr:
		if (fn.Sel.Name == "RawSQL" || fn.Sel.Name == "ExecSQL") && importsPostgresCore(source, fn.X) {
			return 2
		}
		switch fn.Sel.Name {
		case "Exec", "Query", "QueryRow":
			return 1
		case "Prepare":
			return 2
		case "Raw", "Queue":
			return 0
		}
	}
	return -1
}

func importsPostgresCore(source goSource, receiver ast.Expr) bool {
	for _, spec := range source.file.Imports {
		if spec.Path.Value != strconv.Quote(module+"/"+postgresCorePath) {
			continue
		}
		name := "core"
		if spec.Name != nil {
			name = spec.Name.Name
		}
		identifier, ok := receiver.(*ast.Ident)
		return ok && identifier.Name == name
	}
	return false
}

func inlineSQL(query ast.Expr) bool {
	switch expr := query.(type) {
	case *ast.BasicLit:
		return expr.Kind == token.STRING
	case *ast.BinaryExpr:
		return expr.Op == token.ADD
	case *ast.CallExpr:
		return expressionName(expr.Fun) == "Sprintf" && len(expr.Args) > 0 && inlineSQL(expr.Args[0])
	default:
		return false
	}
}

func httpErrorWrite(source goSource, call *ast.CallExpr) (string, error) {
	label := expressionName(call.Fun)
	switch label {
	case "WriteHeader":
		return checkHTTPStatus(source, call, 0)
	case "writeJSON", "writeJSONBytes", "WriteJSON", "WriteJSONBytes":
		return checkHTTPStatus(source, call, 1)
	case "Error", "NotFound":
		receiver, ok := call.Fun.(*ast.SelectorExpr)
		if ok && importsHTTPAs(source.file, expressionName(receiver.X)) {
			return label, nil
		}
	}
	return "", nil
}

func checkHTTPStatus(source goSource, call *ast.CallExpr, pos int) (string, error) {
	if pos >= len(call.Args) || successfulHTTPStatus(source.file, ast.Unparen(call.Args[pos])) {
		return "", nil
	}
	return expressionKey(source, expressionName(call.Fun), call.Args[pos])
}

func importsHTTPAs(file *ast.File, name string) bool {
	for _, spec := range file.Imports {
		if spec.Path.Value != `"net/http"` {
			continue
		}
		return spec.Name == nil && name == "http" || spec.Name != nil && spec.Name.Name == name
	}
	return false
}

func successfulHTTPStatus(file *ast.File, expr ast.Expr) bool {
	switch status := expr.(type) {
	case *ast.BasicLit:
		value, err := strconv.ParseInt(status.Value, 0, 32)
		return status.Kind == token.INT && err == nil && value >= 100 && value < 400
	case *ast.SelectorExpr:
		if !importsHTTPAs(file, expressionName(status.X)) {
			return false
		}
		switch status.Sel.Name {
		case "StatusContinue", "StatusSwitchingProtocols", "StatusProcessing", "StatusEarlyHints",
			"StatusOK", "StatusCreated", "StatusAccepted", "StatusNonAuthoritativeInfo",
			"StatusNoContent", "StatusResetContent", "StatusPartialContent", "StatusMultiStatus",
			"StatusAlreadyReported", "StatusIMUsed",
			"StatusMultipleChoices", "StatusMovedPermanently", "StatusFound", "StatusSeeOther",
			"StatusNotModified", "StatusUseProxy", "StatusTemporaryRedirect", "StatusPermanentRedirect":
			return true
		}
	}
	return false
}

// TestNamedRepositorySQL отмечает литералы и конкатенации в точках исполнения SQL.
func TestNamedRepositorySQL(t *testing.T) {
	current, err := callDebt(productionSources(t), postgresPath, repositorySQL)
	if err != nil {
		t.Fatal(err)
	}
	requireDebt(t, "repository-sql", current)
}

// TestHTTPErrorContract отмечает обход общего writer и известные точки динамического статуса.
func TestHTTPErrorContract(t *testing.T) {
	current, err := callDebt(productionSources(t), httpPath, httpErrorWrite)
	if err != nil {
		t.Fatal(err)
	}
	requireDebt(t, "http-error-writes", current)
}

// TestContractCallGuards проверяет SQL в адаптере и записи 4xx/5xx в обработчике.
func TestContractCallGuards(t *testing.T) {
	const text = `package sample
import net "net/http"
import storage "` + module + "/" + postgresCorePath + `"
const query = "SELECT 1"
func sample(w net.ResponseWriter) {
	conn.Query(ctx, query)
	conn.Query(ctx, "SELECT 2")
	storage.RawSQL(ctx, db, query + suffix)
	storage.ExecSQL(ctx, db, query)
	batch.Queue(fmt.Sprintf("SELECT %s", column))
	w.WriteHeader(net.StatusOK)
	w.WriteHeader(204)
	w.WriteHeader(net.StatusInternalServerError)
	writeJSON(w, 404, body)
	log.Error("допустимо")
	serve(func() { net.NotFound(w, r) })
}
`
	source := parseSource(t, "internal/sample/sample.go", text)
	testCallDebt(t, source, repositorySQL, debt{
		`internal/sample/sample Query "SELECT 2"`:                       1,
		`internal/sample/sample rawSQL query + suffix`:                  1,
		`internal/sample/sample Queue fmt.Sprintf("SELECT %s", column)`: 1,
	})
	testCallDebt(t, source, httpErrorWrite, debt{
		"internal/sample/sample WriteHeader net.StatusInternalServerError": 1,
		"internal/sample/sample writeJSON 404":                             1,
		"internal/sample/sample/serve/func#1 NotFound":                     1,
	})
}

func testCallDebt(t *testing.T, source goSource, rule callRule, want debt) {
	t.Helper()
	got, err := callDebt([]goSource{source}, "internal/sample/", rule)
	if err != nil {
		t.Fatal(err)
	}
	if changes := debtChanges(want, got); len(changes) != 0 {
		t.Fatal(changes)
	}
}
