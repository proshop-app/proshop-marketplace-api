package architecture_test

import (
	"os"
	"strings"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/config"
)

func TestEnvKeysHaveReaders(t *testing.T) {
	makefile, err := os.ReadFile("../../Makefile")
	if err != nil {
		t.Fatal(err)
	}

	read := map[string]bool{
		"GOTOOLCHAIN": true, // Читает сам Go при запуске инструментов из Makefile.
	}
	// Перехватываем чтения ключей даже при неполном окружении.
	_, _ = config.Load(func(key string) (string, bool) {
		read[key] = true
		return "", false
	})

	for _, key := range exportedEnvKeys(string(makefile)) {
		if !read[key] {
			t.Errorf("Makefile экспортирует %s, но потребитель переменную не читает", key)
		}
	}
}

func exportedEnvKeys(makefile string) []string {
	var keys []string
	for _, line := range strings.Split(strings.ReplaceAll(makefile, "\\\n", " "), "\n") {
		line, _, _ = strings.Cut(line, "#")
		declaration, exported := strings.CutPrefix(strings.TrimLeft(line, " "), "export ")
		if !exported {
			continue
		}

		names, _, _ := strings.Cut(declaration, "=")
		names = strings.TrimRight(strings.TrimSpace(names), " :+?!")
		keys = append(keys, strings.Fields(names)...)
	}
	return keys
}
