package offerview

import (
	"encoding/json"
	"strconv"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

// AttributeMatches сверяет характеристику документа с выбором покупателя по правилам поиска:
// значения фасета важнее исходного значения карточки, числа сравниваются как числа.
func AttributeMatches(doc ports.OfferDocument, code string, filter ports.AttributeFilter) bool {
	values, ok := doc.AttributeFacetValues[code]
	if !ok {
		return attributeValueMatches(doc.Attributes[code], filter)
	}
	for _, value := range values {
		raw, _ := json.Marshal(value)
		if attributeValueMatches(raw, filter) {
			return true
		}
	}
	return false
}

func attributeValueMatches(raw json.RawMessage, filter ports.AttributeFilter) bool {
	if len(raw) == 0 {
		return false
	}
	value := string(raw)
	var text string
	isString := json.Unmarshal(raw, &text) == nil
	if isString {
		value = text
	}
	if !withinBounds(value, filter) {
		return false
	}
	if len(filter.Values) == 0 {
		return true
	}
	for _, wanted := range filter.Values {
		if value == wanted || !isString && sameNumber(value, wanted) {
			return true
		}
	}
	return false
}

func withinBounds(value string, filter ports.AttributeFilter) bool {
	if filter.Min == "" && filter.Max == "" {
		return true
	}
	number, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return false
	}
	if filter.Min != "" {
		if bound, _ := strconv.ParseFloat(filter.Min, 64); number < bound {
			return false
		}
	}
	if filter.Max != "" {
		if bound, _ := strconv.ParseFloat(filter.Max, 64); number > bound {
			return false
		}
	}
	return true
}

func sameNumber(value, wanted string) bool {
	number, err := strconv.ParseFloat(value, 64)
	other, otherErr := strconv.ParseFloat(wanted, 64)
	return err == nil && otherErr == nil && number == other
}
