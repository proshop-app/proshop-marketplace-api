package reference

import (
	"bytes"
	"encoding/json"
	"slices"
)

const maxMetadataBytes = 4096

// CleanMetadata проверяет свободные поля записи: объект не больше 4 КиБ;
// metadata.directions — подсказка направлений, только массив строк, ничего не запрещает.
func CleanMetadata(raw json.RawMessage) (json.RawMessage, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return json.RawMessage("{}"), nil
	}
	if len(raw) > maxMetadataBytes {
		return nil, ErrLimit.WithMessage("metadata больше 4 КиБ")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, ErrInvalid.WithMessage("metadata — JSON-объект").Wrap(err)
	}
	if directions, ok := fields["directions"]; ok {
		var codes []string
		if err := json.Unmarshal(directions, &codes); err != nil || codes == nil {
			return nil, ErrInvalid.WithMessage("metadata.directions — массив строк").Wrap(err)
		}
	}
	return canonicalJSON(raw)
}

// Metadata — свободные поля записи.
func (e *Entry) Metadata() json.RawMessage { return slices.Clone(e.state.Metadata) }

// SetMetadata заменяет свободные поля записи целиком.
func (e *Entry) SetMetadata(raw json.RawMessage) (bool, error) {
	metadata, err := CleanMetadata(raw)
	if err != nil {
		return false, err
	}
	if bytes.Equal(metadata, e.state.Metadata) {
		return false, nil
	}
	e.state.Metadata = metadata
	return true, nil
}

// canonicalJSON — JSON с ключами по алфавиту и без пробелов; числа не теряют точность.
func canonicalJSON(raw json.RawMessage) (json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, ErrInvalid.WithMessage("metadata — JSON-объект").Wrap(err)
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return nil, ErrInvalid.WithMessage("metadata — JSON-объект").Wrap(err)
	}
	return canonical, nil
}
