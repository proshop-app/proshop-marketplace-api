package taxonomy

import (
	"encoding/json"
	"sync"

	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

type dictionarySourcesCache struct {
	mu      sync.Mutex
	version int64
	body    []byte
}

func (c *dictionarySourcesCache) response(d taxonomy.Definition) (int64, []byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Версия монотонна: запоздавший запрос не заменяет уже готовый более новый снимок.
	if c.body != nil && d.Version <= c.version {
		return c.version, c.body, nil
	}
	body, err := json.Marshal(DictionarySourcesResponse{
		Version:           d.Version,
		DictionarySources: d.DictionarySources(),
	})
	if err != nil {
		return 0, nil, err
	}
	c.version, c.body = d.Version, append(body, '\n')
	return c.version, c.body, nil
}
