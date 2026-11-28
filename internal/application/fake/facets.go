package fake

import (
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

func attributeMatches(raw json.RawMessage, filter ports.AttributeFilter) bool {
	if len(raw) == 0 {
		return false
	}
	value := string(raw)
	var text string
	isString := json.Unmarshal(raw, &text) == nil
	if isString {
		value = text
	}
	if filter.Min != "" || filter.Max != "" {
		number, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return false
		}
		if filter.Min != "" {
			min, _ := strconv.ParseFloat(filter.Min, 64)
			if number < min {
				return false
			}
		}
		if filter.Max != "" {
			max, _ := strconv.ParseFloat(filter.Max, 64)
			if number > max {
				return false
			}
		}
	}
	if len(filter.Values) == 0 {
		return true
	}
	for _, wanted := range filter.Values {
		if value == wanted {
			return true
		}
		number, err := strconv.ParseFloat(value, 64)
		other, otherErr := strconv.ParseFloat(wanted, 64)
		if !isString && err == nil && otherErr == nil && number == other {
			return true
		}
	}
	return false
}

func fakeFacets(candidates []ports.OfferDocument, query ports.OfferQuery) []ports.Facet {
	out := []ports.Facet{}
	for _, attribute := range facetDefinitions(query) {
		out = append(out, collectFacet(candidates, query, attribute))
	}
	return out
}

func facetDefinitions(query ports.OfferQuery) []taxonomy.Attribute {
	definitions := []taxonomy.Attribute{
		{Code: "category", Name: "Категория площадки", Type: "enum"},
		{Code: "tenant", Name: "Магазин", Type: "enum"},
		{Code: "price", Name: "Цена", Type: "number"},
		{Code: "inStock", Name: "Наличие", Type: "boolean"},
	}
	if query.Facets != nil {
		selected := definitions[:0]
		for _, definition := range definitions {
			if slices.Contains(*query.Facets, ports.FacetCode(definition.Code)) {
				selected = append(selected, definition)
			}
		}
		definitions = selected
	}
	if query.WantsFacet(ports.FacetAttributes) {
		for _, a := range query.FacetFields {
			a.Code = "attr." + a.Code
			definitions = append(definitions, a)
		}
	}
	return definitions
}

func collectFacet(candidates []ports.OfferDocument, query ports.OfferQuery, a taxonomy.Attribute) ports.Facet {
	facet := ports.Facet{
		Code:   a.Code,
		Name:   a.Name,
		Type:   a.Type,
		Unit:   a.Unit,
		Values: []ports.FacetBucket{},
	}
	counts := map[string]int{}
	for _, doc := range candidates {
		if !matches(doc, query, a.Code) {
			continue
		}
		if code, ok := strings.CutPrefix(a.Code, "attr."); ok {
			if values, exists := doc.AttributeFacetValues[code]; exists {
				facet.Count++
				for _, value := range values {
					counts[value]++
				}
				continue
			}
		}
		value := facetValue(doc, a.Code)
		if value == "" {
			continue
		}

		facet.Count++
		switch {
		case a.Code == "price":
			extendPriceRange(&facet, doc.Price, json.Number(value))
		case a.Type == "number":
			extendNumericRange(&facet, json.Number(value))
		default:
			counts[value]++
		}
	}
	for value, count := range counts {
		facet.Values = append(facet.Values, ports.FacetBucket{Value: value, Count: count})
	}
	sort.Slice(facet.Values, func(i, j int) bool { return facet.Values[i].Value < facet.Values[j].Value })
	return facet
}

func facetValue(doc ports.OfferDocument, code string) string {
	switch code {
	case "category":
		return doc.CategoryID
	case "tenant":
		return doc.TenantID
	case "price":
		return strconv.FormatInt(doc.Price, 10)
	case "inStock":
		return strconv.FormatBool(doc.InStock)
	default:
		raw := doc.Attributes[code[len("attr."):]]
		var text string
		if json.Unmarshal(raw, &text) == nil {
			return text
		}
		return string(raw)
	}
}

func extendPriceRange(facet *ports.Facet, price int64, value json.Number) {
	if facet.Min == nil {
		facet.Min = &value
		facet.Max = &value
		return
	}
	min, _ := facet.Min.Int64()
	max, _ := facet.Max.Int64()
	if price < min {
		facet.Min = &value
	}
	if price > max {
		facet.Max = &value
	}
}

func extendNumericRange(facet *ports.Facet, value json.Number) {
	number, _ := value.Float64()
	if facet.Min == nil {
		facet.Min = &value
		facet.Max = &value
		return
	}
	min, _ := facet.Min.Float64()
	max, _ := facet.Max.Float64()
	if number < min {
		facet.Min = &value
	}
	if number > max {
		facet.Max = &value
	}
}

func documentAttributeMatches(doc ports.OfferDocument, code string, filter ports.AttributeFilter) bool {
	values, ok := doc.AttributeFacetValues[code]
	if !ok {
		return attributeMatches(doc.Attributes[code], filter)
	}
	for _, value := range values {
		raw, _ := json.Marshal(value)
		if attributeMatches(raw, filter) {
			return true
		}
	}
	return false
}
