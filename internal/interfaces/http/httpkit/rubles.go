package httpkit

import (
	"encoding/json"
	"strings"

	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// MaxPublicKopecks сохраняет различимость копейки в браузерном Number.
const MaxPublicKopecks int64 = 999_999_999_999_999

// Rubles хранит копейки на границе HTTP и пишет точное JSON-число рублей.
// Доменные Money и служебные контракты сохраняют прежнюю сериализацию копеек.
type Rubles int64

// MarshalJSON сериализует копейки как числовые рубли.
func (value Rubles) MarshalJSON() ([]byte, error) {
	if value > Rubles(MaxPublicKopecks) || value < -Rubles(MaxPublicKopecks) {
		return nil, money.ErrOverflow
	}
	return []byte(money.FromKopecks(int64(value)).String()), nil
}

// UnmarshalJSON считывает числовые рубли в целые копейки.
func (value *Rubles) UnmarshalJSON(raw []byte) error {
	parsed, err := ParseRubles(string(raw))
	if err != nil {
		return err
	}
	*value = Rubles(parsed.Kopecks())
	return nil
}

// ParseRubles разбирает публичную сумму без вещественной арифметики.
func ParseRubles(raw string) (money.Money, error) {
	if !json.Valid([]byte(raw)) || raw == "null" || strings.ContainsAny(raw, "eE+\"") {
		return money.Money{}, money.ErrInvalid
	}
	if _, fraction, point := strings.Cut(raw, "."); point && len(fraction) > 2 {
		return money.Money{}, money.ErrInvalid.WithMessage("сумма в рублях — не больше двух знаков после точки")
	}
	value, err := money.ParseRubles(raw)
	if err != nil {
		return money.Money{}, err
	}
	if value.Kopecks() > MaxPublicKopecks || value.Kopecks() < -MaxPublicKopecks {
		return money.Money{}, money.ErrOverflow
	}
	return value, nil
}

// RublesPointer преобразует необязательную сумму в рублёвое поле.
func RublesPointer(value *int64) *Rubles {
	if value == nil {
		return nil
	}
	result := Rubles(*value)
	return &result
}
