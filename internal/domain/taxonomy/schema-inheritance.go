package taxonomy

import (
	"maps"
	"slices"
)

type schemaExpansion struct {
	source   map[string]Schema
	resolved map[string]Schema
	visiting map[string]bool
}

// ExpandSchemas разворачивает единственный исходник схем перед сохранением снимка.
// Абстрактные наборы не попадают в API; optional наследуется и может расширяться.
func ExpandSchemas(source map[string]Schema) (map[string]Schema, error) {
	resolved, err := expandSchemas(source)
	if err != nil {
		return nil, err
	}
	out := map[string]Schema{}
	for name, schema := range resolved {
		if !source[name].Abstract {
			out[name] = schema
		}
	}
	return out, nil
}

// expandSchemas сохраняет абстрактные схемы для проверки итоговой идентичности.
func expandSchemas(source map[string]Schema) (map[string]Schema, error) {
	state := schemaExpansion{
		source:   source,
		resolved: map[string]Schema{},
		visiting: map[string]bool{},
	}
	for name := range source {
		if _, err := state.expand(name); err != nil {
			return nil, err
		}
	}
	return state.resolved, nil
}

func (s schemaExpansion) expand(name string) (Schema, error) {
	if schema, found := s.resolved[name]; found {
		return schema, nil
	}
	recipe, found := s.source[name]
	if !found || !ValidCode(name) || s.visiting[name] {
		return Schema{}, ErrInvalid.WithMessage("неизвестный родитель или цикл схем: " + name)
	}
	s.visiting[name] = true
	var parent Schema
	if recipe.Extends != "" {
		var err error
		parent, err = s.expand(recipe.Extends)
		if err != nil {
			return Schema{}, err
		}
	}
	schema, err := mergeSchema(name, parent, recipe)
	if err != nil {
		return Schema{}, err
	}
	s.visiting[name] = false
	s.resolved[name] = schema
	return schema, nil
}

func mergeSchema(name string, parent, recipe Schema) (Schema, error) {
	schema := Schema{
		Attributes:       slices.Clone(parent.Attributes),
		Optional:         slices.Clone(parent.Optional),
		FacetOverrides:   maps.Clone(parent.FacetOverrides),
		FacetLayout:      parent.FacetLayout,
		Identity:         parent.Identity,
		IdentityWarnings: parent.IdentityWarnings,
	}
	schema.inheritIdentity(recipe)
	if err := schema.mergeFields(name, recipe); err != nil {
		return Schema{}, err
	}
	schema.inheritFacets(recipe)
	if len(schema.Attributes) == 0 {
		return Schema{}, ErrInvalid.WithMessage("пустая схема: " + name)
	}
	return schema, nil
}

func (s *Schema) inheritIdentity(recipe Schema) {
	if recipe.Identity != nil {
		s.Identity = recipe.Identity
	}
	if recipe.IdentityWarnings != nil {
		s.IdentityWarnings = recipe.IdentityWarnings
	}
	// Снимок не разделяет изменяемые списки и указатели с исходником и соседями.
	if s.Identity != nil {
		s.Identity = &SchemaIdentity{
			Model: slices.Clone(s.Identity.Model),
			Axes:  slices.Clone(s.Identity.Axes),
			Exact: slices.Clone(s.Identity.Exact),
		}
	}
	if s.IdentityWarnings != nil {
		warnings := *s.IdentityWarnings
		s.IdentityWarnings = &warnings
	}
}

func (s *Schema) mergeFields(name string, recipe Schema) error {
	for _, code := range recipe.Attributes {
		if slices.Contains(s.Attributes, code) {
			return ErrInvalid.WithMessage("повтор унаследованного поля: " + name + "." + code)
		}
		s.Attributes = append(s.Attributes, code)
	}
	seen := map[string]bool{}
	for _, code := range recipe.Optional {
		if !slices.Contains(s.Attributes, code) || seen[code] {
			return ErrInvalid.WithMessage("неверный optional: " + name + "." + code)
		}
		seen[code] = true
		if !slices.Contains(s.Optional, code) {
			s.Optional = append(s.Optional, code)
		}
	}
	return nil
}

func (s *Schema) inheritFacets(recipe Schema) {
	if len(recipe.FacetOverrides) > 0 {
		if s.FacetOverrides == nil {
			s.FacetOverrides = map[string]FacetOverride{}
		}
		maps.Copy(s.FacetOverrides, recipe.FacetOverrides)
	}
	if recipe.FacetLayout != nil {
		s.FacetLayout = recipe.FacetLayout
	}
	if s.FacetLayout != nil {
		s.FacetLayout = &FacetLayout{
			Primary:    slices.Clone(s.FacetLayout.Primary),
			Additional: slices.Clone(s.FacetLayout.Additional),
		}
	}
}

// ExpandSchemaSource проверяет ссылки даже в абстрактных наборах, не вошедших в API.
func (d Definition) ExpandSchemaSource() (map[string]Schema, error) {
	fields := d.Fields()
	for name, schema := range d.Schemas {
		for _, code := range schema.Attributes {
			if _, found := fields[code]; !found {
				return nil, ErrInvalid.WithMessage("неизвестное поле исходника схемы: " + name + "." + code)
			}
		}
	}
	resolved, err := expandSchemas(d.Schemas)
	if err != nil {
		return nil, err
	}
	out := map[string]Schema{}
	for name, schema := range resolved {
		if err := schema.validateFacetOverrides(name, fields); err != nil {
			return nil, err
		}
		if err := schema.validateIdentity(name, fields); err != nil {
			return nil, err
		}
		if !d.Schemas[name].Abstract {
			out[name] = schema
		}
	}
	return out, nil
}
