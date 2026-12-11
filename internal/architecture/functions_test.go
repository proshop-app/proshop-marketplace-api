package architecture_test

import (
	"go/ast"
	"path"
	"strconv"
	"strings"
	"testing"
)

const (
	functionLineLimit = 40
	parameterLimit    = 4
)

type functionSource struct {
	key       string
	node      ast.Node
	signature *ast.FuncType
}

type functionVisitor struct {
	key     string
	counts  map[string]int
	collect func(functionSource)
}

func (v functionVisitor) Visit(node ast.Node) ast.Visitor {
	switch n := node.(type) {
	case *ast.FuncLit:
		v.counts[v.key]++
		v.key += "/func#" + strconv.Itoa(v.counts[v.key])
		v.collect(functionSource{key: v.key, node: n, signature: n.Type})
	case *ast.CallExpr:
		v = v.child(expressionName(n.Fun))
	case *ast.AssignStmt:
		v = v.child(expressionNames(n.Lhs))
	case *ast.KeyValueExpr:
		v = v.child(expressionName(n.Key))
	case *ast.ValueSpec:
		for _, name := range n.Names {
			v = v.child(name.Name)
		}
	}
	return v
}

func (v functionVisitor) child(name string) functionVisitor {
	if name != "" {
		v.key += "/" + name
	}
	return v
}

func expressionNames(expressions []ast.Expr) string {
	names := make([]string, 0, len(expressions))
	for _, expr := range expressions {
		names = append(names, expressionName(expr))
	}
	return strings.Join(names, ",")
}

func walkFunctions(source goSource, collect func(functionSource)) {
	counts := make(map[string]int)
	for _, declaration := range source.file.Decls {
		key := source.pkg
		if fn, ok := declaration.(*ast.FuncDecl); ok {
			key += "/" + functionName(source, fn, counts)
			collect(functionSource{key: key, node: fn, signature: fn.Type})
		}
		ast.Walk(functionVisitor{key: key, counts: counts, collect: collect}, declaration)
	}
}

func functionName(source goSource, fn *ast.FuncDecl, counts map[string]int) string {
	if recv := receiverName(fn); recv != "" {
		return recv + "." + fn.Name.Name
	}
	if fn.Name.Name == "init" {
		key := path.Base(source.name) + "/init"
		counts[key]++
		return key + "#" + strconv.Itoa(counts[key])
	}
	return fn.Name.Name
}

func functionDebt(sources []goSource) debt {
	result := make(debt)
	for _, source := range sources {
		walkFunctions(source, func(fn functionSource) {
			first := source.fset.PositionFor(fn.node.Pos(), false).Line
			last := source.fset.PositionFor(fn.node.End(), false).Line
			if lines := last - first + 1; lines > functionLineLimit {
				result["lines "+fn.key] = lines
			}
			if count := parameterCount(fn.signature.Params); count > parameterLimit {
				result["parameters "+fn.key] = count
			}
		})
	}
	return result
}

func parameterCount(fields *ast.FieldList) int {
	count := 0
	for _, field := range fields.List {
		count += max(1, len(field.Names))
	}
	return count
}

// TestFunctionSizeAndArity ограничивает физические строки и входные параметры рабочих функций.
func TestFunctionSizeAndArity(t *testing.T) {
	requireDebt(t, "functions", functionDebt(productionSources(t)))
}

// TestFunctionGuard проверяет границы, методы с параметрами типа и вложенные замыкания.
func TestFunctionGuard(t *testing.T) {
	text := `package sample
type box[T, U any] struct{}
func (*box[T, U]) method(a, b, c, d, e int) (int, error) {
	handle := func(a, b, c, d int, args ...int) {
		register(func(int, int, int, int, int) {})
	}
	return 0, nil
}
func limit(a, b, c, d int) {
` + strings.Repeat("\n", 38) + `}
func long() {
	//line elsewhere.go:99
` + strings.Repeat("\n", 38) + `}`
	source := parseSource(t, "internal/sample/sample.go", text)
	want := debt{
		"parameters internal/sample/box.method":                               5,
		"parameters internal/sample/box.method/handle/func#1":                 5,
		"parameters internal/sample/box.method/handle/func#1/register/func#1": 5,
		"lines internal/sample/long":                                          41,
	}
	got := functionDebt([]goSource{source})
	if changes := debtChanges(want, got); len(changes) != 0 {
		t.Fatal(changes)
	}
}
