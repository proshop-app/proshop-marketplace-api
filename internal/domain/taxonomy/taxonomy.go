// Package taxonomy — строгие схемы карточек площадки, которыми управляет оператор.
package taxonomy

import "regexp"

var codePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// ValueMeta задаёт данные отображения справочного значения.
type ValueMeta struct {
	SecondaryLabel string   `json:"secondaryLabel,omitempty" yaml:"secondaryLabel,omitempty"`
	Covers         []string `json:"covers,omitempty" yaml:"covers,omitempty"`
	Order          *int     `json:"order,omitempty" yaml:"-"`
	Hex            string   `json:"hex,omitempty" yaml:"hex,omitempty"`
	Swatch         string   `json:"swatch,omitempty" yaml:"swatch,omitempty"`
}

// Attribute — скалярное поле; код имеет один тип и единицу во всей площадке.
type Attribute struct {
	dictionarySearchTerms map[string][]string

	FacetOptions        []string             `json:"facetOptions,omitempty" yaml:"-"`
	FacetValuesByValue  map[string][]string  `json:"facetValuesByValue,omitempty" yaml:"-"`
	Format              string               `json:"format,omitempty" yaml:"format,omitempty"`
	SearchTermsByValue  map[string][]string  `json:"searchTermsByValue,omitempty" yaml:"searchTermsByValue,omitempty"`
	ValuesMeta          map[string]ValueMeta `json:"valuesMeta,omitempty" yaml:"valuesMeta,omitempty"`
	Code                string               `json:"code" yaml:"code"`
	Name                string               `json:"name" yaml:"name"`
	DisplayName         string               `json:"displayName,omitempty" yaml:"displayName,omitempty"`
	Hint                string               `json:"hint,omitempty" yaml:"hint,omitempty"`
	DictionarySelection bool                 `json:"dictionarySelection,omitempty" yaml:"dictionarySelection,omitempty"`
	Type                string               `json:"type" yaml:"type"`
	Dictionary          string               `json:"dictionary,omitempty" yaml:"dictionary,omitempty"`
	Values              []string             `json:"values,omitempty" yaml:"-"`
	Unit                string               `json:"unit,omitempty" yaml:"unit,omitempty"`
	Facet               bool                 `json:"facet" yaml:"facet"`
	Description         string               `json:"description,omitempty" yaml:"description,omitempty"`
	DictionaryNote      string               `json:"dictionaryNote,omitempty" yaml:"dictionaryNote,omitempty"`
	Example             string               `json:"example,omitempty" yaml:"example,omitempty"`
	RequiredReason      string               `json:"requiredReason,omitempty" yaml:"requiredReason,omitempty"`
	Multiple            bool                 `json:"multiple,omitempty" yaml:"multiple,omitempty"`
	Variant             bool                 `json:"variant,omitempty" yaml:"variant,omitempty"`
	Deprecated          bool                 `json:"deprecated,omitempty" yaml:"deprecated,omitempty"`
}

// SchemaIdentity задаёт поля модели, оси и точные идентификаторы варианта.
type SchemaIdentity struct {
	Model []string `json:"model" yaml:"model"`
	Axes  []string `json:"axes" yaml:"axes"`
	Exact []string `json:"exact,omitempty" yaml:"exact,omitempty"`
}

// Schema хранит порядок полей и режим переходного выпуска идентичности.
type Schema struct {
	Identity *SchemaIdentity `json:"identity,omitempty" yaml:"identity,omitempty"`
	// Указатель отличает наследование от явного отключения предупреждений.
	IdentityWarnings *bool                    `json:"identityWarnings,omitempty" yaml:"identityWarnings,omitempty"`
	Extends          string                   `json:"extends,omitempty" yaml:"extends,omitempty"`
	Abstract         bool                     `json:"abstract,omitempty" yaml:"abstract,omitempty"`
	Attributes       []string                 `json:"attributes" yaml:"attributes"`
	Optional         []string                 `json:"optional,omitempty" yaml:"optional,omitempty"`
	FacetOverrides   map[string]FacetOverride `json:"facetOverrides,omitempty" yaml:"facetOverrides,omitempty"`
	FacetLayout      *FacetLayout             `json:"facetLayout,omitempty" yaml:"facetLayout,omitempty"`
	Filters          []Filter                 `json:"filters" yaml:"-"`
}

// Definition — неизменяемый снимок версии таксономии.
type Definition struct {
	// FacetKeys — отсортированное объединение фильтров всех листьев.
	FacetKeys   []string `json:"facetKeys" yaml:"-"`
	RootFilters []Filter `json:"rootFilters" yaml:"-"`

	// SelectionValues заполняется только при публикации из реестра.
	SelectionValues map[string]DictionaryValues `json:"selectionValues,omitempty" yaml:"-"`

	DictionaryBindings []DictionaryBinding `json:"dictionaryBindings,omitempty" yaml:"dictionaryBindings,omitempty"`
	Version            int64               `json:"version" yaml:"version"`
	Attributes         []Attribute         `json:"attributes" yaml:"attributes"`
	Schemas            map[string]Schema   `json:"schemas" yaml:"schemas"`
	Categories         []Category          `json:"categories" yaml:"categories"`
}

// ValidCode исключает пути и служебные символы в именах динамических полей.
func ValidCode(code string) bool { return codePattern.MatchString(code) }

// Fields возвращает глобальные определения для поиска по нескольким категориям.
func (d Definition) Fields() map[string]Attribute {
	out := make(map[string]Attribute, len(d.Attributes))
	for _, a := range d.Attributes {
		out[a.Code] = a
	}
	return out
}
