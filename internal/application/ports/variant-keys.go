package ports

import "context"

// DictionaryResolver разрешает значения любого словаря идентичности.
type DictionaryResolver interface {
	ResolveDictionary(context.Context, string, string) (string, bool, error)
}

// DictionaryBatchResolver разрешает уникальные значения одного словаря без нечёткого поиска.
type DictionaryBatchResolver interface {
	ResolveDictionaryBatch(context.Context, string, []string) (map[string]string, error)
}
