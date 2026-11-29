package catalog

import (
	"slices"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

// MaxAttributeFacets — бюджет агрегаций по характеристикам в одном запросе.
const MaxAttributeFacets = taxonomy.MaxAttributeFilters

var builtinFacetOrder = [...]string{
	taxonomy.FilterCategory,
	taxonomy.FilterSeller,
	taxonomy.FilterPrice,
	taxonomy.FilterInStock,
}

type categoryDisplay struct {
	attributes []string
	filters    []taxonomy.Filter
	sources    map[string][]string
	priorities bool
}

func (v *taxonomyDisplay) buildCategoryDisplay() map[string]categoryDisplay {
	panels := make(map[string]categoryDisplay)
	var visit func(taxonomy.Category) categoryDisplay
	visit = func(node taxonomy.Category) categoryDisplay {
		if len(node.Children) == 0 {
			schema := v.definition.Schemas[node.Schema]
			panel := categoryDisplay{attributes: schema.Attributes, filters: schema.Filters}
			for code, source := range v.sources[node.ID] {
				for _, filter := range panel.filters {
					if filter.Code == code {
						panel.addSource(code, source)
						break
					}
				}
			}
			panels[node.ID] = panel
			return panel
		}
		panel := categoryDisplay{filters: node.PriorityFilters, priorities: node.FacetLayout != nil}
		for _, child := range node.Children {
			for code, sources := range visit(child).sources {
				for _, source := range sources {
					panel.addSource(code, source)
				}
			}
		}
		panels[node.ID] = panel
		return panel
	}
	visit(taxonomy.Category{Children: v.definition.Categories, PriorityFilters: v.definition.RootFilters})
	return panels
}

func (p *categoryDisplay) addSource(code, source string) {
	if p.sources == nil {
		p.sources = map[string][]string{}
	}
	if !slices.Contains(p.sources[code], source) {
		p.sources[code] = append(p.sources[code], source)
	}
}

func (p categoryDisplay) apply(query *ports.OfferQuery, fields map[string]taxonomy.Attribute) []taxonomy.Filter {
	order := make([]taxonomy.Filter, 0, min(len(p.filters), MaxAttributeFacets)+len(builtinFacetOrder))
	query.FacetFields = []taxonomy.Attribute{}
	includeAttributes := query.WantsFacet(ports.FacetAttributes)
	requested := listingFacetKeys(query)
	var selection []ports.FacetCode
	if !p.priorities {
		for _, code := range builtinFacetOrder {
			if wire := wireBuiltin(code); query.WantsFacet(wire) || requested[string(wire)] {
				order = append(order, taxonomy.Filter{Code: code, Primary: true})
			}
		}
	}
	for _, filter := range p.filters {
		if code := wireBuiltin(filter.Code); code != "" {
			if query.WantsFacet(code) || requested[string(code)] {
				selection = append(selection, code)
				order = append(order, filter)
			}
			continue
		}
		if (includeAttributes || requested["attr."+filter.Code]) && len(query.FacetFields) < MaxAttributeFacets {
			query.FacetFields = append(query.FacetFields, fields[filter.Code])
			order = append(order, filter)
		}
	}
	if p.priorities {
		if includeAttributes {
			selection = append(selection, ports.FacetAttributes)
		}
		query.Facets = &selection
	}
	return order
}

func wireBuiltin(code string) ports.FacetCode {
	switch code {
	case taxonomy.FilterPrice:
		return ports.FacetPrice
	case taxonomy.FilterInStock:
		return ports.FacetInStock
	case taxonomy.FilterSeller:
		return ports.FacetTenant
	case taxonomy.FilterCategory:
		return ports.FacetCategory
	}
	return ""
}
