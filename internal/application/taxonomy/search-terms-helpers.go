package taxonomy

import (
	"maps"
	"reflect"
	"slices"

	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

// YAML не содержит вычисленных Values. При изменении только поисковых выражений
// используем опубликованный снимок, чтобы случайно не обновить остальные справочники.
func searchTermsAttributeUpdate(previous, input []taxonomy.Attribute) ([]taxonomy.Attribute, bool) {
	out := slices.Clone(input)
	for i := range out {
		out[i].Values = nil
		out[i].FacetOptions = nil
		out[i].FacetValuesByValue = nil
	}
	if len(previous) != len(out) {
		return out, false
	}
	for index, current := range previous {
		if input[index].Values != nil {
			return out, false
		}
		next := out[index]
		current.Values = nil
		current.FacetOptions = nil
		current.FacetValuesByValue = nil
		current.SearchTermsByValue = nil
		next.SearchTermsByValue = nil
		if !reflect.DeepEqual(current, next) {
			return out, false
		}
	}
	for index, current := range previous {
		out[index].Values = slices.Clone(current.Values)
		out[index].FacetOptions = slices.Clone(current.FacetOptions)
		out[index].FacetValuesByValue = maps.Clone(current.FacetValuesByValue)
		for value, facets := range out[index].FacetValuesByValue {
			out[index].FacetValuesByValue[value] = slices.Clone(facets)
		}
	}
	return out, true
}
