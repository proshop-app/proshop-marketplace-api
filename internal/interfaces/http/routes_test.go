package http

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

var budgetNames = map[httpkit.RequestClass]string{
	httpkit.ReadRequest:       "read",
	httpkit.CheckoutRequest:   "checkout",
	httpkit.WriteRequest:      "write",
	httpkit.BackgroundRequest: "background",
	httpkit.ImportRequest:     "import",
}

func routes(deps Deps) []httpkit.Route {
	routes, _ := assemble(deps)
	return routes
}

func TestRouteTableMatchesBaseline(t *testing.T) {
	want, err := os.ReadFile("testdata/routes.tsv")
	if err != nil {
		t.Fatal(err)
	}
	entries, guards := assemble(Deps{})
	var got []string
	for _, entry := range entries {
		method, class, protection := routeSnapshotFields(entry)
		if entry.Protection != "" && guards[entry.Protection] == nil {
			t.Errorf("%s %s: не подключена защита %s", method, entry.Path, protection)
		}
		for _, path := range append([]string{entry.Path}, entry.Aliases...) {
			got = append(got, strings.Join([]string{method, path, class, protection}, "\t"))
		}
	}
	slices.Sort(got)
	if expected := strings.Split(strings.TrimSuffix(string(want), "\n"), "\n"); !slices.Equal(got, expected) {
		t.Fatalf(
			"таблица маршрутов изменилась (было %d, стало %d):\n%s",
			len(expected),
			len(got),
			strings.Join(got, "\n"),
		)
	}
	t.Logf("Совпало регистраций: %d", len(got))
}

func routeSnapshotFields(entry httpkit.Route) (string, string, string) {
	method, class, protection := entry.Method, budgetNames[entry.Class], string(entry.Protection)
	if method == "" {
		method = "*"
		class = "-"
	}
	if protection == "" {
		protection = "-"
	}
	return method, class, protection
}
