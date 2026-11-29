package taxonomy

import (
	"encoding/json"
	"fmt"
	"strconv"
)

// ItemSelection сохраняет все три состояния поля marketplace.itemId в снимке магазина.
type ItemSelection int64

// SeparateItem соответствует явному выбору отдельной записи.
const SeparateItem ItemSelection = -1

// UnmarshalJSON различает явный null и выбранный десятичный номер.
func (id *ItemSelection) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*id = SeparateItem
		return nil
	}
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	n, err := ParseItemID(value)
	if err != nil {
		return err
	}
	*id = ItemSelection(n)
	return nil
}

// MarshalJSON сохраняет состояние выбора для повторной доставки снимка.
func (id ItemSelection) MarshalJSON() ([]byte, error) {
	if id <= 0 {
		return []byte("null"), nil
	}
	return json.Marshal(strconv.FormatInt(int64(id), 10))
}

// ParseItemID разбирает положительный bigint без ведущих нулей.
func ParseItemID(value string) (int64, error) {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < 1 || strconv.FormatInt(n, 10) != value {
		return 0, fmt.Errorf("недопустимый номер товара площадки")
	}
	return n, nil
}
