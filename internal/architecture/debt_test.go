package architecture_test

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type debt map[string]int

func readDebt(r io.Reader) (debt, error) {
	result := make(debt)
	lines := bufio.NewScanner(r)
	for line := 1; lines.Scan(); line++ {
		key, raw, ok := strings.Cut(lines.Text(), "\t")
		value, err := strconv.Atoi(raw)
		if !ok || key == "" || err != nil || value < 1 || result[key] != 0 {
			return nil, fmt.Errorf("строка %d ведомости: некорректная или повторная запись %q", line, lines.Text())
		}
		result[key] = value
	}
	return result, lines.Err()
}

func debtChanges(baseline, current debt) []string {
	var problems []string
	for _, key := range slices.Sorted(maps.Keys(current)) {
		before, after := baseline[key], current[key]
		switch {
		case before == 0:
			problems = append(problems, fmt.Sprintf("%s: новый долг (%d)", key, after))
		case after > before:
			problems = append(problems, fmt.Sprintf("%s: рост долга (%d → %d)", key, before, after))
		case after < before:
			problems = append(problems, fmt.Sprintf("%s: уменьшить запись ведомости до %d", key, after))
		}
	}
	for _, key := range slices.Sorted(maps.Keys(baseline)) {
		if current[key] == 0 {
			problems = append(problems, key+": удалить погашенную запись ведомости")
		}
	}
	return problems
}

func requireDebt(t *testing.T, name string, current debt) {
	t.Helper()
	file, err := os.Open("testdata/" + name + ".tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	}()
	baseline, err := readDebt(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range debtChanges(baseline, current) {
		t.Error(problem)
	}
}

// TestDebtGuard проверяет рост, погашение и замену символа при неизменном размере.
func TestDebtGuard(t *testing.T) {
	baseline, err := readDebt(strings.NewReader("grown\t1\nreduced\t2\nremoved\t1\nkept\t1\n"))
	if err != nil {
		t.Fatal(err)
	}
	current := debt{"grown": 2, "reduced": 1, "new": 1, "kept": 1}
	want := []string{
		"grown: рост долга (1 → 2)",
		"new: новый долг (1)",
		"reduced: уменьшить запись ведомости до 1",
		"removed: удалить погашенную запись ведомости",
	}
	if got := debtChanges(baseline, current); !slices.Equal(got, want) {
		t.Fatalf("изменения ведомости: %v, ожидается %v", got, want)
	}
	if got := debtChanges(baseline, baseline); len(got) != 0 {
		t.Fatalf("совпадающие ведомости: %v", got)
	}
	for _, raw := range []string{"x", "x\t0", "x\t1\nx\t2", "\t1", "x\ttrue"} {
		if _, err := readDebt(strings.NewReader(raw)); err == nil {
			t.Errorf("принята некорректная ведомость %q", raw)
		}
	}
}
