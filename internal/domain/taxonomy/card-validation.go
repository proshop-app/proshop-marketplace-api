package taxonomy

import (
	"encoding/json"
	"maps"
	"math"
	"sort"
	"strings"
	"unicode/utf8"
)

// Card — отдельный блок площадки в проекции магазина.
type Card struct {
	ItemID     ItemSelection              `json:"itemId,omitempty"`
	Price      *json.Number               `json:"price,omitempty"`
	CategoryID string                     `json:"categoryId"`
	Attributes map[string]json.RawMessage `json:"attributes"`
	Published  bool                       `json:"published"`
}

// Issue — стабильный ключ и поле ошибки, доступные оператору.
type Issue struct {
	Code      string `json:"code"`
	Attribute string `json:"attribute,omitempty"`
	Message   string `json:"message,omitempty"`
}

// Publication — результат проверки и доверенный контекст поисковой проекции.
type Publication struct {
	AttributeFacetValues map[string][]string        `json:"attributeFacetValues,omitempty"`
	Schema               string                     `json:"schema,omitempty"`
	AttributeSearchTerms map[string][]string        `json:"attributeSearchTerms,omitempty"`
	CategoryName         string                     `json:"categoryName"`
	Version              int64                      `json:"version"`
	CategoryID           string                     `json:"categoryId"`
	CategoryPath         []string                   `json:"categoryPath"`
	Attributes           map[string]json.RawMessage `json:"attributes"`
	Issues               []Issue                    `json:"issues"`
	Published            bool                       `json:"published"`
}

// CurrentAttributes отдаёт характеристики из проекции, исключая выведенный из оборота код.
func (p Publication) CurrentAttributes() map[string]json.RawMessage {
	if _, found := p.Attributes[retiredColorAttribute]; !found {
		return p.Attributes
	}
	attributes := maps.Clone(p.Attributes)
	delete(attributes, retiredColorAttribute)
	return attributes
}

// Check проверяет все поля, собирая ошибки в детерминированном порядке.
func (d Definition) Check(card *Card) Publication {
	var category CategorySchema
	var path []string
	found := false
	if card != nil {
		category, path, found = d.Category(card.CategoryID)
	}
	return checkCategory(d.Version, category, path, found, card)
}

func checkCategory(version int64, category CategorySchema, path []string, found bool, card *Card) Publication {
	p := Publication{
		Version:              version,
		Attributes:           map[string]json.RawMessage{},
		AttributeSearchTerms: map[string][]string{},
		AttributeFacetValues: map[string][]string{},
		Issues:               []Issue{},
	}
	if card == nil {
		p.Issues = append(p.Issues, Issue{Code: "taxonomy.card_missing"})
		return p
	}
	p.CategoryID = card.CategoryID
	if !found {
		p.Issues = append(p.Issues, Issue{Code: "taxonomy.category_unknown"})
		return p
	}
	p.Schema = category.Schema
	p.CategoryPath = path
	p.CategoryName = category.FullName()
	fields := make(map[string]bool, len(category.Attributes))
	for _, a := range category.Attributes {
		if a.Code == retiredColorAttribute {
			continue
		}
		fields[a.Code] = true
		raw, exists := card.Attributes[a.Code]
		if identityEmpty(raw) && category.Identity.contains(a.Code) && !a.Required && !a.DictionarySelection {
			continue
		}
		if !exists {
			if a.Required {
				p.Issues = append(p.Issues, Issue{Code: "taxonomy.required", Attribute: a.Code})
			}
			continue
		}
		issue := a.check(raw)
		if issue == "taxonomy.dictionary_value" {
			p.Issues = append(p.Issues, Issue{
				Code:      "taxonomy.dictionary_value",
				Attribute: a.Code,
				Message:   "Выберите подтверждённое значение из справочника раздела",
			})
			continue
		}
		if issue != "" {
			p.Issues = append(p.Issues, Issue{Code: issue, Attribute: a.Code})
		} else {
			p.Attributes[a.Code] = append(json.RawMessage(nil), raw...)
			if values := a.facetValues(raw); len(values) > 0 {
				p.AttributeFacetValues[a.Code] = values
			}
			if terms := a.searchTerms(raw); len(terms) > 0 {
				p.AttributeSearchTerms[a.Code] = terms
			}
		}
	}
	for code := range card.Attributes {
		if !fields[code] && code != retiredColorAttribute {
			p.Issues = append(p.Issues, Issue{Code: "taxonomy.attribute_unknown", Attribute: code})
		}
	}
	sort.Slice(p.Issues, func(i, j int) bool { return p.Issues[i].Attribute < p.Issues[j].Attribute })
	if !card.Published {
		p.Issues = append(p.Issues, Issue{Code: "taxonomy.unpublished"})
	}
	p.Published = card.Published && len(p.Issues) == 0
	if !p.Published {
		p.Attributes = map[string]json.RawMessage{}
		p.AttributeSearchTerms = map[string][]string{}
		p.AttributeFacetValues = map[string][]string{}
	}
	p.Issues = append(p.Issues, category.Identity.issues(card.Attributes)...)
	return p
}

func (a Attribute) check(raw json.RawMessage) string {
	if strings.TrimSpace(string(raw)) == "null" || !json.Valid(raw) {
		return "taxonomy.type"
	}
	switch a.Type {
	case "string", "enum":
		var value string
		if json.Unmarshal(raw, &value) != nil {
			return "taxonomy.type"
		}
		if strings.TrimSpace(value) == "" || utf8.RuneCountInString(value) > 1024 {
			return "taxonomy.type"
		}
		if a.DictionarySelection {
			if _, found := a.ValuesMeta[value]; !found {
				return "taxonomy.dictionary_value"
			}
		}
		if a.Type == "enum" {
			for _, allowed := range a.Values {
				if value == allowed {
					return ""
				}
			}
			return "taxonomy.enum_value"
		}
	case "boolean":
		var value bool
		if json.Unmarshal(raw, &value) != nil {
			return "taxonomy.type"
		}
	case "number":
		var value any
		decoder := json.NewDecoder(strings.NewReader(string(raw)))
		decoder.UseNumber()
		if decoder.Decode(&value) != nil {
			return "taxonomy.type"
		}
		number, ok := value.(json.Number)
		if !ok {
			return "taxonomy.type"
		}
		f, err := number.Float64()
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return "taxonomy.type"
		}
	}
	return ""
}
