package taxonomy

import "slices"

// Category ссылается на схему только в листе, чтобы дерево не дублировало атрибуты.
type Category struct {
	FacetLayout     *FacetLayout `json:"facetLayout,omitempty" yaml:"facetLayout,omitempty"`
	PriorityFilters []Filter     `json:"priorityFilters,omitempty" yaml:"-"`
	Axis            string       `json:"axis,omitempty" yaml:"axis,omitempty"`
	// NameScope ограничивает редакционную уникальность имён разделом аудитории.
	NameScope bool `json:"nameScope,omitempty" yaml:"nameScope,omitempty"`
	// Definition задаёт границу вида изделия, а не поисковые синонимы.
	Definition string `json:"definition,omitempty" yaml:"definition,omitempty"`
	Icon       string `json:"icon,omitempty" yaml:"icon,omitempty"`
	ID         string `json:"id" yaml:"id"`
	Name       string `json:"name" yaml:"name"`
	Title      string `json:"title,omitempty" yaml:"title,omitempty"`
	Slug       string `json:"slug" yaml:"slug"`
	Schema     string `json:"schema,omitempty" yaml:"schema,omitempty"`
	// Moderation — политика допуска узла: auto, manual или forbidden; пусто — наследуется.
	Moderation string     `json:"moderation,omitempty" yaml:"moderation,omitempty"`
	Children   []Category `json:"children,omitempty" yaml:"children,omitempty"`
}

// SchemaAttribute содержит обязательность только в контексте схемы.
type SchemaAttribute struct {
	Attribute
	Required bool `json:"required"`
}

// CategorySchema собирается из одного снимка, без обращения к реестру.
type CategorySchema struct {
	Identity *SchemaIdentity `json:"identity,omitempty"`
	Category
	Attributes []SchemaAttribute `json:"attributes"`
}

// FullName сохраняет самостоятельное имя для публикации и поискового фасета.
func (c Category) FullName() string {
	if c.Title != "" {
		return c.Title
	}
	return c.Name
}

// Category возвращает полную схему и путь от корня до узла.
func (d Definition) Category(id string) (CategorySchema, []string, bool) {
	scope, found := d.categoryContext(id)
	return scope.Category, scope.Path, found
}

func (d Definition) categoryContext(id string) (checkContext, bool) {
	var pathBuffer [MaxDepth]string
	category, path, policy := findCategory(d.Categories, id, pathBuffer[:0], "auto")
	if category == nil {
		return checkContext{Category: CategorySchema{Attributes: []SchemaAttribute{}}}, false
	}
	schema := d.Schemas[category.Schema]
	fields := categorySchema(*category, d.schemaFields(schema), schema)
	d.selectCategoryFields(&fields, path, d.dictionaryBindingIndex())
	return checkContext{Category: fields, Path: path, Policy: policy}, true
}

func findCategory(nodes []Category, id string, path []string, inherited string) (*Category, []string, string) {
	for i := range nodes {
		node := &nodes[i]
		policy := inheritModerationPolicy(inherited, node.Moderation)
		next := append(path, node.ID)
		if node.ID == id {
			return node, next, policy
		}
		if found, foundPath, foundPolicy := findCategory(node.Children, id, next, policy); found != nil {
			return found, foundPath, foundPolicy
		}
	}
	return nil, nil, "auto"
}

func (d Definition) schemaFields(schema Schema) map[string]Attribute {
	fields := make(map[string]Attribute, len(schema.Attributes))
	if len(schema.Attributes) == 0 {
		return fields
	}
	for _, code := range schema.Attributes {
		fields[code] = Attribute{}
	}
	// Для одной карточки размещаем в памяти только определения её схемы.
	for i := range d.Attributes {
		field := &d.Attributes[i]
		if _, exists := fields[field.Code]; exists {
			fields[field.Code] = *field
		}
	}
	return fields
}

func categorySchema(category Category, fields map[string]Attribute, schema Schema) CategorySchema {
	result := CategorySchema{
		Category:   category,
		Identity:   schema.Identity,
		Attributes: make([]SchemaAttribute, 0, len(schema.Attributes)),
	}
	for _, code := range schema.Attributes {
		result.Attributes = append(result.Attributes, SchemaAttribute{
			Attribute: fields[code],
			Required:  !slices.Contains(schema.Optional, code),
		})
	}
	return result
}
