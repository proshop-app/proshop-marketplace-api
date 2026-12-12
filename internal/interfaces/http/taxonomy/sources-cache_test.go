package taxonomy

import (
	"sync"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

func TestDictionarySourcesCacheReusesVersionUnderConcurrency(t *testing.T) {
	var cache dictionarySourcesCache
	bodies := make([][]byte, 16)
	var requests sync.WaitGroup
	requests.Add(len(bodies))
	for i := range bodies {
		go func() {
			defer requests.Done()
			version, body, err := cache.response(taxonomy.Definition{Version: 1})
			if err != nil || version != 1 {
				t.Error(version, err)
			}
			bodies[i] = body
		}()
	}
	requests.Wait()
	body := bodies[0]
	for _, again := range bodies {
		if len(again) == 0 || len(body) == 0 || &again[0] != &body[0] {
			t.Fatal("кэш версии построен повторно")
		}
	}

	version, next, err := cache.response(taxonomy.Definition{Version: 2})
	if err != nil || version != 2 || &next[0] == &body[0] {
		t.Fatal("новая версия не пересчитана", version, err)
	}
	version, late, err := cache.response(taxonomy.Definition{Version: 1})
	if err != nil || version != 2 || &late[0] != &next[0] {
		t.Fatal("поздний старый снимок затёр кэш", version, err)
	}
}
