package architecture_test

import (
	"path"
	"strconv"
	"strings"
	"testing"
)

const (
	fakePath         = applicationPath + "fake"
	httpPath         = "internal/interfaces/http/"
	postgresPath     = "internal/infrastructure/postgres/"
	postgresCorePath = postgresPath + "core"
)

// TestApplicationModuleBoundaries проверяет прямые зависимости рабочих пакетов.
func TestApplicationModuleBoundaries(t *testing.T) {
	for _, source := range productionSources(t) {
		for _, spec := range source.file.Imports {
			imported, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			target, ok := strings.CutPrefix(imported, module+"/")
			if ok && !allowedDependency(source.name, target) {
				t.Errorf(
					"%s: зависимость %s → %s проходит мимо границы",
					source.fset.Position(spec.Pos()),
					source.pkg,
					target,
				)
			}
		}
	}
}

func allowedDependency(file, target string) bool {
	source := path.Dir(file)
	if packageWithin(target, fakePath) && !packageWithin(source, fakePath) {
		return false
	}
	if from, ok := strings.CutPrefix(source, applicationPath); ok {
		if to, ok := strings.CutPrefix(target, applicationPath); ok {
			return allowedApplicationImport(from, to, strings.TrimPrefix(file, applicationPath))
		}
	}
	if packageWithin(source, httpPath+"httpkit") && strings.HasPrefix(target, httpPath) {
		return packageWithin(target, httpPath+"httpkit")
	}
	if from, ok := strings.CutPrefix(source, postgresPath); ok {
		if to, ok := strings.CutPrefix(target, postgresPath); ok {
			return allowedPostgresImport(topPackage(from), topPackage(to))
		}
		if target == strings.TrimSuffix(postgresPath, "/") {
			return from == "pgtest"
		}
	}
	if packageWithin(source, postgresCorePath) {
		return target == applicationPath+"ports" || packageWithin(target, "pkg")
	}
	return true
}

func allowedApplicationImport(source, target, file string) bool {
	if packageWithin(source, "fake") && packageWithin(target, "fake") {
		return allowedFakeImport(source, target)
	}

	source = topPackage(source)
	if source == topPackage(target) || topPackage(target) == "ports" {
		return true
	}
	switch target {
	// Исполнитель outbox зависит от контекстов только через переданные обработчики.
	case "taskexecutor":
		return source == "checkout" || source == "moneyrefund"
	// fake сверяет фильтры тем же правилом, что и рекламный подбор.
	case "offerview":
		return source == "buyer" || source == "cart" || source == "catalog" || source == "promotion" ||
			source == "fake"
	case "pricing":
		return source == "cart" || source == "checkout"
	case "catalog":
		return file == "promotion/storefront.go" || file == "fake/buyer-features.go"
	default:
		return false
	}
}

func allowedFakeImport(source, target string) bool {
	if source == target {
		return true
	}
	if source != "fake" {
		return false
	}
	switch target {
	case "fake/catalog", "fake/clock", "fake/messaging", "fake/platform", "fake/transaction":
		return true
	default:
		return false
	}
}

func allowedPostgresImport(source, target string) bool {
	if source == target || target == "core" {
		return true
	}
	switch source {
	case "transaction", "pgtest", "integration":
		return true
	default:
		return false
	}
}

func topPackage(name string) string {
	first, _, _ := strings.Cut(name, "/")
	return first
}

func packageWithin(name, root string) bool {
	return name == root || strings.HasPrefix(name, root+"/")
}

// TestDependencyGuard проверяет одноимённые подпакеты и запрещённые связи между контекстами.
func TestDependencyGuard(t *testing.T) {
	cases := []struct {
		source string
		target string
		want   bool
	}{
		{applicationPath + "checkout/quote.go", applicationPath + "checkout/delivery", true},
		{applicationPath + "checkout/delivery/quote.go", applicationPath + "checkout", true},
		{applicationPath + "checkout/delivery/quote.go", applicationPath + "cart/delivery", false},
		{applicationPath + "checkout/quote.go", applicationPath + "ports/transaction", true},
		{applicationPath + "promotion/storefront.go", applicationPath + "catalog", true},
		{applicationPath + "promotion/list.go", applicationPath + "catalog", false},
		{"cmd/marketplace/server.go", fakePath + "/fixture", false},
		{fakePath + "/store.go", fakePath + "/transaction", true},
		{fakePath + "/store.go", fakePath + "/messaging", true},
		{fakePath + "/store.go", fakePath + "/fixture", false},
		{fakePath + "/messaging/events.go", fakePath + "/transaction", false},
		{fakePath + "/transaction/store.go", fakePath, false},
		{httpPath + "httpkit/errors.go", httpPath + "checkout", false},
		{httpPath + "checkout/routes.go", httpPath + "httpkit", true},
		{postgresPath + "pgtest/pgtest.go", strings.TrimSuffix(postgresPath, "/"), true},
		{postgresPath + "checkout/get.go", strings.TrimSuffix(postgresPath, "/"), false},
		{postgresPath + "checkout/get.go", postgresPath + "cart", false},
		{postgresPath + "checkout/get.go", postgresPath + "core", true},
		{postgresCorePath + "/values.go", "internal/domain/catalog", false},
		{postgresCorePath + "/values.go", applicationPath + "catalog", false},
		{postgresCorePath + "/pools.go", applicationPath + "ports", true},
		{postgresCorePath + "/pools.go", "pkg/errs", true},
		{postgresPath + "transaction/scope.go", postgresPath + "checkout", true},
	}
	for _, tc := range cases {
		if got := allowedDependency(tc.source, tc.target); got != tc.want {
			t.Errorf("%s → %s: разрешено %t, ожидается %t", tc.source, tc.target, got, tc.want)
		}
	}
}
