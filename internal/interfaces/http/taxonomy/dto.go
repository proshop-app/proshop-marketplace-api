package taxonomy

import (
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type dictionaryBindingInput struct {
	Mode         *string   `json:"mode"`
	Dictionaries *[]string `json:"dictionaries"`
}

// DictionaryBindingsResponse содержит версию и привязки словарей таксономии.
type DictionaryBindingsResponse struct {
	Version            int64                        `json:"version"`
	DictionaryBindings []taxonomy.DictionaryBinding `json:"dictionaryBindings"`
}

// RevalidationCursor задаёт позицию страницы ошибок переоценки.
type RevalidationCursor struct {
	TenantID  ids.TenantID  `json:"tenantId"`
	ProductID ids.ProductID `json:"productId"`
}

// DictionarySourcesResponse содержит версию и источники значений таксономии.
type DictionarySourcesResponse struct {
	Version           int64                          `json:"version"`
	DictionarySources map[string]map[string][]string `json:"dictionarySources"`
}

// CategorySchema представляет схему характеристик категории.
type CategorySchema struct {
	taxonomy.CategorySchema
	Filters []taxonomy.Filter `json:"filters"`
}
