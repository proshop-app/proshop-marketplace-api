package catalog

import (
	"encoding/json"
	"errors"
)

// ItemAttributes содержит значения товарных характеристик, прошедшие проверку схемой категории.
type ItemAttributes map[string]ItemAttribute

// ItemAttribute сохраняет исходный тип скаляра или элементов списка характеристик.
type ItemAttribute struct {
	text   *string
	number *json.Number
	flag   *bool
	list   []ItemAttribute
}

// UnmarshalJSON принимает значения характеристик в формате таксономии.
func (v *ItemAttribute) UnmarshalJSON(data []byte) error {
	*v = ItemAttribute{}
	if len(data) == 0 {
		return errors.New("пустая характеристика")
	}
	switch data[0] {
	case '"':
		return json.Unmarshal(data, &v.text)
	case 't', 'f':
		return json.Unmarshal(data, &v.flag)
	case '[':
		return json.Unmarshal(data, &v.list)
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return json.Unmarshal(data, &v.number)
	default:
		return errors.New("неизвестный тип характеристики")
	}
}

// MarshalJSON кодирует значение с сохранением точности чисел.
func (v ItemAttribute) MarshalJSON() ([]byte, error) {
	switch {
	case v.text != nil:
		return json.Marshal(v.text)
	case v.number != nil:
		return json.Marshal(v.number)
	case v.flag != nil:
		return json.Marshal(v.flag)
	default:
		return json.Marshal(v.list)
	}
}
