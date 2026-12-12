package architecture_test

import (
	"go/ast"
	"go/token"
	"path"
	"strconv"
	"strings"
	"testing"
)

type typeOrigin struct {
	pkg     string
	imports map[string]string
	expr    ast.Expr
}

type boolTypes map[string]typeOrigin

func indexBoolTypes(sources []goSource) boolTypes {
	names := make(map[string]string)
	for _, source := range sources {
		names[source.pkg] = source.file.Name.Name
	}
	index := make(boolTypes)
	for _, source := range sources {
		imports := packageImports(source, names)
		for _, decl := range source.file.Decls {
			if group, ok := decl.(*ast.GenDecl); ok && group.Tok == token.TYPE {
				for _, spec := range group.Specs {
					typ := spec.(*ast.TypeSpec)
					key := source.pkg + "." + typ.Name.Name
					index[key] = typeOrigin{pkg: source.pkg, imports: imports, expr: typ.Type}
				}
			}
		}
	}
	return index
}

func packageImports(source goSource, names map[string]string) map[string]string {
	imports := make(map[string]string)
	for _, spec := range source.file.Imports {
		name, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		if relative, ok := strings.CutPrefix(name, module+"/"); ok {
			local := names[relative]
			if spec.Name != nil {
				local = spec.Name.Name
			}
			imports[local] = relative
		}
	}
	return imports
}

func (types boolTypes) isBool(origin typeOrigin, visited map[string]bool) bool {
	var key string
	switch expr := origin.expr.(type) {
	case *ast.Ident:
		key = origin.pkg + "." + expr.Name
		if _, defined := types[key]; !defined {
			return expr.Name == "bool"
		}
	case *ast.SelectorExpr:
		pkg := origin.imports[expressionName(expr.X)]
		key = pkg + "." + expr.Sel.Name
	case *ast.Ellipsis:
		origin.expr = expr.Elt
		return types.isBool(origin, visited)
	case *ast.ParenExpr:
		origin.expr = expr.X
		return types.isBool(origin, visited)
	default:
		return false
	}
	next, ok := types[key]
	if !ok || visited[key] {
		return false
	}
	visited[key] = true
	return types.isBool(next, visited)
}

func booleanDebt(sources []goSource) debt {
	index := indexBoolTypes(sources)
	names := make(map[string]string)
	for _, source := range sources {
		names[source.pkg] = source.file.Name.Name
	}
	result := make(debt)
	for _, source := range sources {
		imports := packageImports(source, names)
		walkFunctions(source, func(fn functionSource) {
			for _, name := range booleanParameters(index, fn.signature, typeOrigin{pkg: source.pkg, imports: imports}) {
				result["bool "+fn.key+"/"+name] = 1
			}
		})
	}
	return result
}

func booleanParameters(index boolTypes, signature *ast.FuncType, origin typeOrigin) []string {
	var names []string
	for i, field := range signature.Params.List {
		origin.expr = field.Type
		if !index.isBool(origin, make(map[string]bool)) {
			continue
		}
		if len(field.Names) == 0 {
			names = append(names, "#"+strconv.Itoa(i+1))
		}
		for _, name := range field.Names {
			names = append(names, name.Name)
		}
	}
	return names
}

// TestNoBooleanModeParameters отслеживает вывод булевых параметров из рабочих сигнатур.
func TestNoBooleanModeParameters(t *testing.T) {
	requireDebt(t, "boolean-parameters", booleanDebt(productionSources(t)))
}

// TestBooleanParameterGuard проверяет локальные и межпакетные псевдонимы и поля DTO.
func TestBooleanParameterGuard(t *testing.T) {
	inputs := map[string]string{
		"flags.go":  "package flags; type Enabled = bool",
		"shadow.go": "package shadow; type bool int; func allowed(bool) {}",
		"sample.go": `package sample
import f "` + module + `/internal/flags"
type Enabled = f.Enabled
type Input struct { Enabled bool }
func allowed(in Input, hints []bool) {}
func rejected(on Enabled, opts ...bool) { _ = func(bool, int) {} }
`,
	}
	var sources []goSource
	for filename, text := range inputs {
		dir := strings.TrimSuffix(filename, ".go")
		sources = append(sources, parseSource(t, path.Join("internal", dir, filename), text))
	}
	want := debt{
		"bool internal/sample/rejected/on":          1,
		"bool internal/sample/rejected/opts":        1,
		"bool internal/sample/rejected/_/func#1/#1": 1,
	}
	if changes := debtChanges(want, booleanDebt(sources)); len(changes) != 0 {
		t.Fatal(changes)
	}
}
