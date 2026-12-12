package architecture_test

import (
	"fmt"
	"go/ast"
	"strings"
	"testing"
)

const (
	applicationPath = "internal/application/"
	aggregateKey    = "internal/domain/checkout/Checkout"
	methodLimit     = 15
)

type methodSets map[string]map[string]struct{}

func declaredMethods(sources []goSource) methodSets {
	sets := make(methodSets)
	for _, source := range sources {
		for _, decl := range source.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil {
				continue
			}
			key := source.pkg + "/" + receiverName(fn)
			if sets[key] == nil {
				sets[key] = make(map[string]struct{})
			}
			sets[key][fn.Name.Name] = struct{}{}
		}
	}
	return sets
}

func scenarioDebt(sets methodSets) debt {
	result := make(debt)
	for key, methods := range sets {
		if !strings.HasPrefix(key, applicationPath) {
			continue
		}
		receiver := key[strings.LastIndexByte(key, '/')+1:]
		if ast.IsExported(receiver) {
			addSurfaceDebt(result, key, methods, ast.IsExported)
		}
	}
	return result
}

func aggregateDebt(sets methodSets) debt {
	result := make(debt)
	addSurfaceDebt(result, aggregateKey, sets[aggregateKey], includeMethod)
	return result
}

func includeMethod(string) bool { return true }

func addSurfaceDebt(result debt, key string, methods map[string]struct{}, include func(string) bool) {
	var names []string
	for name := range methods {
		if include(name) {
			names = append(names, name)
		}
	}
	if len(names) > methodLimit {
		for _, name := range names {
			result[key+"."+name] = 1
		}
	}
}

// TestApplicationScenarioSurface следит за публичными методами именованных типов приложения.
func TestApplicationScenarioSurface(t *testing.T) {
	requireDebt(t, "scenario-methods", scenarioDebt(declaredMethods(productionSources(t))))
}

// TestAggregateSurface следит за всеми методами агрегата Checkout, включая закрытые.
func TestAggregateSurface(t *testing.T) {
	requireDebt(t, "aggregate-methods", aggregateDebt(declaredMethods(productionSources(t))))
}

// TestSurfaceGuard проверяет исключение закрытых методов приложения и замену метода агрегата.
func TestSurfaceGuard(t *testing.T) {
	var source strings.Builder
	source.WriteString("package sample\ntype Service struct{}\ntype Checkout struct{}\n")
	for i := range methodLimit {
		fmt.Fprintf(&source, "func (Service) M%d() {}\nfunc (*Checkout) M%d() {}\n", i, i)
	}
	source.WriteString("func (Service) internal() {}\nfunc (Checkout) internal() {}\n")
	app := parseSource(t, applicationPath+"sample/sample.go", source.String())
	domain := parseSource(t, "internal/domain/checkout/sample.go", source.String())
	sets := declaredMethods([]goSource{app, domain})
	if got := scenarioDebt(sets); len(got) != 0 {
		t.Fatalf("порог публичных методов: %v", got)
	}
	before := aggregateDebt(sets)
	if len(before) != methodLimit+1 || before[aggregateKey+".internal"] != 1 {
		t.Fatalf("методы агрегата: %v", before)
	}
	delete(sets[aggregateKey], "internal")
	sets[aggregateKey]["replacement"] = struct{}{}
	changes := debtChanges(before, aggregateDebt(sets))
	if len(changes) != 2 {
		t.Fatalf("замена метода при прежнем количестве: %v", changes)
	}
}
