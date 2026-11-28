package jobs

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

func TestScheduledRunnersUseSharedLease(t *testing.T) {
	runners := map[string]string{
		"index-maintenance.go": "check",
		"model-key-stats.go":   "RunOnce",
		"moderation.go":        "Run",
		"orders.go":            "Run",
		"outbox-ready.go":      "RunOnce",
		"outbox-retries.go":    "Run",
		"reference.go":         "RunOnce",
	}
	for path, entry := range runners {
		t.Run(path, func(t *testing.T) {
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}

			usesSharedLease := false
			for _, decl := range file.Decls {
				method, ok := decl.(*ast.FuncDecl)
				if !ok || method.Name.Name != entry {
					continue
				}
				ast.Inspect(method.Body, func(node ast.Node) bool {
					call, ok := node.(*ast.CallExpr)
					if ok {
						if name, ok := call.Fun.(*ast.Ident); ok && name.Name == "runUnderLease" {
							usesSharedLease = true
						}
					}
					return true
				})
			}
			if !usesSharedLease {
				t.Errorf("%s должен вызывать общий запуск под арендой", entry)
			}
			ast.Inspect(file, func(node ast.Node) bool {
				if selector, ok := node.(*ast.SelectorExpr); ok && selector.Sel.Name == "ErrIntervalTaken" {
					t.Error("занятый интервал должен разбираться в общем запуске")
				}
				return true
			})
		})
	}
}
