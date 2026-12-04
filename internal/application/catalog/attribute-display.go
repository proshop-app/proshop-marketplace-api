package catalog

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/colorpalette"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/variantref"
)

// OfferAttribute — характеристика предложения в порядке схемы категории.
type OfferAttribute struct {
	Code  string              `json:"code"`
	Name  string              `json:"name"`
	Value json.RawMessage     `json:"value"`
	Meta  *taxonomy.ValueMeta `json:"meta,omitempty"`
}

// TaxonomyPresentation хранит прогретый снимок для всех покупательских представлений каталога.
type TaxonomyPresentation struct {
	display   atomic.Pointer[taxonomyDisplay]
	displayMu sync.Mutex
}

type taxonomyDisplay struct {
	definition        taxonomy.Definition
	fields            map[string]taxonomy.Attribute
	sources           map[string]map[string]string
	categories        map[string]categoryDisplay
	searchFacetFields map[string]taxonomy.Attribute
}

type facetDisplay struct {
	taxonomy *taxonomyDisplay
	sources  map[string][]string
	order    []taxonomy.Filter
}

type valueOrder struct {
	position *int
	first    float64
	last     float64
	numeric  bool
}

// RefreshTaxonomyDisplay прогревает снимок для карточек и вариантов вне HTTP-запросов.
func (q *TaxonomyPresentation) RefreshTaxonomyDisplay(
	ctx context.Context, load func(context.Context, int64) (taxonomy.Definition, error),
) error {
	known := int64(-1)
	if current := q.display.Load(); current != nil {
		known = current.definition.Version
	}
	definition, err := load(ctx, known)
	if err == nil && definition.Version > known {
		q.displayFor(definition)
	}
	return err
}

func (q *TaxonomyPresentation) displayFor(definition taxonomy.Definition) *taxonomyDisplay {
	if current := q.display.Load(); current != nil && current.definition.Version == definition.Version {
		return current
	}
	q.displayMu.Lock()
	defer q.displayMu.Unlock()

	current := q.display.Load()
	if current != nil && current.definition.Version == definition.Version {
		return current
	}
	view := &taxonomyDisplay{
		definition: definition,
		fields:     definition.Fields(),
		sources:    definition.SelectionSources(),
	}
	view.categories = view.buildCategoryDisplay()
	view.searchFacetFields = view.collectSearchFacetFields()
	if current == nil || current.definition.Version < definition.Version {
		q.display.Store(view)
	}
	return view
}

// OfferAttributes собирает покупательское представление из прогретого снимка.
func (q *TaxonomyPresentation) OfferAttributes(doc ports.OfferDocument) []OfferAttribute {
	v := q.display.Load()
	out := make([]OfferAttribute, 0, len(doc.Attributes))
	if v == nil || len(doc.Attributes) == 0 {
		return out
	}
	for _, code := range v.categories[doc.CategoryID].attributes {
		raw, exists := doc.Attributes[code]
		if !exists {
			continue
		}
		field := v.fields[code]
		attr := OfferAttribute{Code: code, Name: field.BuyerName(), Value: raw}
		var value string
		if (field.Type == "enum" || field.Type == "string") && json.Unmarshal(raw, &value) == nil {
			attr.Meta = v.categoryValueMeta(doc.CategoryID, field, value).DisplayMeta()
		}
		out = append(out, attr)
	}
	return out
}

func (v *taxonomyDisplay) categoryValueMeta(
	categoryID string, field taxonomy.Attribute, value string,
) taxonomy.ValueMeta {
	source := v.sources[categoryID][field.Code]
	return v.valueMeta(field, []string{source}, value)
}

func (v *taxonomyDisplay) valueMeta(field taxonomy.Attribute, dictionaries []string, value string) taxonomy.ValueMeta {
	if field.DictionarySelection && v != nil {
		return v.definition.SharedValueMeta(dictionaries, value)
	}
	return field.ValuesMeta[value]
}

func (v *taxonomyDisplay) variantAttributes(offer ports.OfferDocument) []VariantValue {
	if offer.Variants == nil {
		return []VariantValue{}
	}
	axes := make([]VariantValue, 0, len(offer.Variants.Axes))
	for _, axis := range offer.Variants.Axes {
		value := VariantValue{Code: axis.Code, Value: axis.Value}
		if axis.Code == colorpalette.Dictionary {
			v.presentVariantColor(offer, &value)
		}
		if v != nil {
			value.Meta = v.categoryValueMeta(offer.CategoryID, v.fields[axis.Code], value.Value).DisplayMeta()
		}
		axes = append(axes, value)
	}
	return axes
}

func (v *taxonomyDisplay) presentVariantOption(option *VariantOption, offers []ports.OfferDocument) {
	if v == nil {
		return
	}
	field, found := v.fields[option.Code]
	if !found {
		return
	}
	option.Name = field.BuyerName()
	if !field.DictionarySelection {
		orderVariantEnum(option.Values, field.Values)
		return
	}
	var dictionaries []string
	for _, offer := range offers {
		source := v.sources[offer.CategoryID][field.Code]
		if source != "" && !slices.Contains(dictionaries, source) {
			dictionaries = append(dictionaries, source)
		}
	}
	for i := range option.Values {
		value := &option.Values[i]
		value.Meta = v.valueMeta(field, dictionaries, value.Value).DisplayMeta()
	}
	sortAttributeValues(
		option.Values,
		func(value VariantValue) string {
			return value.Value
		},
		func(value VariantValue) *int {
			if value.Meta == nil {
				return nil
			}
			return value.Meta.Order
		},
	)
}

func orderVariantEnum(values []VariantValue, options []string) {
	if len(options) == 0 {
		return
	}
	positions := make(map[string]int, len(values))
	for _, value := range values {
		positions[value.Value] = len(options)
	}
	for i, value := range options {
		positions[value] = i
	}
	slices.SortStableFunc(values, func(a, b VariantValue) int {
		return cmp.Compare(positions[a.Value], positions[b.Value])
	})
}

func sortAttributeValues[T any](
	values []T,
	valueOf func(T) string,
	orderOf func(T) *int,
) {
	orders := make(map[string]valueOrder, len(values))
	for _, item := range values {
		value := valueOf(item)
		first, last, numeric := numberRange(value)
		orders[value] = valueOrder{
			position: orderOf(item),
			first:    first,
			last:     last,
			numeric:  numeric,
		}
	}
	slices.SortStableFunc(values, func(a, b T) int {
		return compareValueOrder(orders[valueOf(a)], orders[valueOf(b)])
	})
}

func compareValueOrder(a, b valueOrder) int {
	switch {
	case a.position != nil && b.position != nil && *a.position != *b.position:
		return cmp.Compare(*a.position, *b.position)
	case a.position != nil && b.position == nil:
		return -1
	case a.position == nil && b.position != nil:
		return 1
	case a.numeric && b.numeric:
		if first := cmp.Compare(a.first, b.first); first != 0 {
			return first
		}
		return cmp.Compare(a.last, b.last)
	case a.numeric:
		return -1
	case b.numeric:
		return 1
	}
	return 0
}

// numberRange разбирает одиночную маркировку и диапазоны с типографскими тире.
func numberRange(value string) (float64, float64, bool) {
	parts := strings.FieldsFunc(value, func(r rune) bool {
		return r == '-' || r == '–' || r == '—'
	})
	if len(parts) == 0 || len(parts) > 2 {
		return 0, 0, false
	}
	first, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(parts[0]), ",", "."), 64)
	if err != nil {
		return 0, 0, false
	}
	last := first
	if len(parts) == 2 {
		last, err = strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(parts[1]), ",", "."), 64)
	}
	return first, last, err == nil && !math.IsInf(first, 0) && !math.IsInf(last, 0) && first <= last
}

func (v *taxonomyDisplay) presentVariantColor(offer ports.OfferDocument, value *VariantValue) {
	name, _ := taxonomy.ReadColorName(offer.Attributes[taxonomy.ColorName])
	var bases []string
	if v != nil {
		bases = v.fields[colorpalette.Dictionary].FacetValuesByValue[value.Value]
	}
	base, name, valid := taxonomy.VariantColor(value.Value, name, colorpalette.Values(), bases)
	if valid {
		value.Value = base
	}
	value.ChoiceKey = variantref.ColorChoiceKey(value.Value, normalizedAxisText(name))
	value.ColorName = &name
}
