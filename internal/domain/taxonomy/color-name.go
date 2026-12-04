package taxonomy

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ColorName — код свободного названия оттенка SKU.
const ColorName = "color_name"

// ReadColorName сохраняет написание для подписи и проверяет длину после trim.
func ReadColorName(raw json.RawMessage) (string, bool) {
	var name string
	if json.Unmarshal(raw, &name) != nil || !utf8.ValidString(name) || strings.ContainsFunc(name, colorNameControl) {
		return "", false
	}
	name = strings.TrimSpace(name)
	return name, name != "" && utf8.RuneCountInString(name) <= 80
}

// VariantColor переводит прежний справочный оттенок в базу по однозначной связи.
func VariantColor(value, name string, palette, bases []string) (string, string, bool) {
	if slices.Contains(palette, value) {
		return value, name, true
	}
	if len(bases) != 1 || !slices.Contains(palette, bases[0]) {
		return "", "", false
	}
	if name == "" {
		name = value
	}
	return bases[0], name, true
}

func colorNameControl(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
}
