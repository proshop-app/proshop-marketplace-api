package reference

import (
	"bytes"
	"encoding/json"
	"slices"
	"time"
)

// SameContent сравнивает содержимое записей без версии, ревизии и времени:
// по нему откат проверяет, что запись не менялась после откатываемой ревизии.
func SameContent(a, b *EntryState) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	left, leftErr := content(*a)
	right, rightErr := content(*b)
	if leftErr != nil || rightErr != nil {
		// Сравнение образов сохраняет прежний результат для двух несериализуемых состояний.
		return leftErr != nil && rightErr != nil
	}
	return bytes.Equal(left, right)
}

func content(state EntryState) ([]byte, error) {
	state = cloneState(state)
	state.CreatedAt = time.Time{}
	return json.Marshal(state)
}

func cloneState(state EntryState) EntryState {
	state.Aliases = sortedAliases(slices.Clone(state.Aliases))
	if state.Aliases == nil {
		state.Aliases = []AliasState{}
	}
	if len(state.Metadata) == 0 {
		state.Metadata = json.RawMessage("{}")
	} else {
		state.Metadata = slices.Clone(state.Metadata)
	}
	return state
}
