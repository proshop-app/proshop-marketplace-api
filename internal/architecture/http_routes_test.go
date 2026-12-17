package architecture_test

import (
	"go/ast"
	"go/token"
	"path"
	"strconv"
	"strings"
	"testing"
)

const httpModule = "github.com/proshop-app/proshop-marketplace/" + httpPath

// Допустимые связи по общим контрактам представлений и разбора запросов.
var httpContextImports = map[string]map[string]bool{
	"buyer": {
		"catalog/view":     true,
		"participant/view": true,
	},
	"delivery": {
		"checkout/request": true,
	},
	"returns": {
		"checkout/request": true,
	},
	"participant": {
		"moderation/query": true,
	},
	"order": {
		"checkout/view": true,
	},
	"promotion": {
		"catalog/query":    true,
		"catalog/view":     true,
		"participant/view": true,
	},
}

// TestHTTPRouteLocations удерживает объявления и регистрацию маршрутов в известных файлах.
func TestHTTPRouteLocations(t *testing.T) {
	for _, source := range productionSources(t) {
		if source.pkg == strings.TrimSuffix(httpPath, "/") || strings.HasPrefix(source.pkg, httpPath) {
			checkHTTPRouteLocations(t, source)
			checkHTTPContextImports(t, source)
		}
	}
}

func checkHTTPRouteLocations(t *testing.T, source goSource) {
	t.Helper()
	contextPath, _ := strings.CutPrefix(source.pkg, httpPath)
	tableFile := contextPath != source.pkg && contextPath != "httpkit" &&
		!strings.Contains(contextPath, "/") && path.Base(source.name) == "routes.go"
	ast.Inspect(source.file, func(node ast.Node) bool {
		switch expr := node.(type) {
		case *ast.CallExpr:
			name := expressionName(expr.Fun)
			if (name == "Handle" || name == "HandleFunc" || name == "NewServeMux") &&
				source.name != httpPath+"server.go" {
				t.Errorf("%s: %s разрешён только в HTTP server.go", source.fset.Position(expr.Pos()), name)
			}
		case *ast.CompositeLit:
			if routeTable(expr) && !tableFile {
				t.Errorf("%s: таблица маршрутов должна быть в routes.go контекста", source.fset.Position(expr.Pos()))
			}
		case *ast.ValueSpec:
			if !tableFile && anyRoutePath(expr.Values) {
				t.Errorf("%s: пути маршрутов объявляются в routes.go контекста", source.fset.Position(expr.Pos()))
			}
		}
		return true
	})
}

func routeTable(expr *ast.CompositeLit) bool {
	typ := expr.Type
	if array, ok := typ.(*ast.ArrayType); ok {
		typ = array.Elt
	}
	return expressionName(typ) == "Endpoint"
}

func anyRoutePath(values []ast.Expr) bool {
	for _, expr := range values {
		literal, ok := expr.(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			continue
		}
		text, err := strconv.Unquote(literal.Value)
		if err == nil && (strings.HasPrefix(text, "/api/v1/") || strings.HasPrefix(text, "/internal/reference")) {
			return true
		}
	}
	return false
}

func checkHTTPContextImports(t *testing.T, source goSource) {
	t.Helper()
	relative, ok := strings.CutPrefix(source.pkg, httpPath)
	if !ok {
		return
	}
	contextName, _, _ := strings.Cut(relative, "/")
	for _, spec := range source.file.Imports {
		target, found := strings.CutPrefix(strings.Trim(spec.Path.Value, `"`), httpModule)
		if !found || target == "httpkit" || strings.HasPrefix(target, contextName+"/") {
			continue
		}
		if !httpContextImports[contextName][target] {
			t.Errorf("%s: импорт HTTP-контекста %s не разрешён", source.fset.Position(spec.Pos()), target)
		}
	}
}
