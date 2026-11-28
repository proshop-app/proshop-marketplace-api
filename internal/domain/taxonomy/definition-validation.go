package taxonomy

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
)

const (
	// MaxAttributes защищает от ошибочно разросшегося глобального каталога.
	MaxAttributes = 4096
	// MaxSchemaAttributes согласован с максимумом характеристик документа в sc-search v5.
	MaxSchemaAttributes = 256
	// MaxCategories ограничивает размер операторского дерева.
	MaxCategories = 4096
	// MaxDepth ограничивает глубину дерева.
	MaxDepth = 16
)

var (
	slugPattern       = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	categoryIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,127}$`)
)

type categoryValidation struct {
	ids       map[string]bool
	slugs     map[string]bool
	fullNames map[string]bool
	schemas   map[string]Schema
}

// Validate проверяет дерево и согласованность глобальных кодов.
func (d Definition) Validate() error {
	if d.Version < 1 || d.Version > MaxTaxonomyVersion || len(d.Categories) == 0 {
		return ErrInvalid.WithMessage("нужны положительная версия и категории")
	}
	if len(d.Attributes) > MaxAttributes {
		return ErrInvalid.WithMessage("слишком много определений атрибутов")
	}
	codes, err := d.validateSchemas()
	if err != nil {
		return err
	}
	tree := categoryValidation{
		ids:       map[string]bool{},
		slugs:     map[string]bool{},
		fullNames: map[string]bool{},
		schemas:   d.Schemas,
	}
	if err := tree.validate(d.Categories, 1); err != nil {
		return err
	}
	return d.validateDictionaryBindings(codes)
}

func (v categoryValidation) validate(categories []Category, depth int) error {
	if depth > MaxDepth && len(categories) > 0 {
		return ErrInvalid.WithMessage("дерево слишком глубокое")
	}
	names := map[string]bool{}
	for _, category := range categories {
		if err := v.validateCategory(category, depth, names); err != nil {
			return err
		}
		if err := v.validate(category.Children, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (v categoryValidation) validateCategory(c Category, depth int, names map[string]bool) error {
	if c.Axis != "" && !ValidCode(c.Axis) || utf8.RuneCountInString(c.Definition) > 1024 {
		return ErrInvalid.WithMessage("неверная ось или длинное определение вида изделия")
	}
	if c.Icon != "" && (depth != 1 || !ValidIcon(c.Icon)) {
		return ErrInvalid.WithMessage("недопустимая иконка категории")
	}
	if c.Moderation != "" && c.Moderation != "auto" && c.Moderation != "manual" && c.Moderation != "forbidden" {
		return ErrInvalid.WithMessage("неизвестная политика модерации")
	}
	invalidName := strings.TrimSpace(c.Name) == "" || utf8.RuneCountInString(c.Name) > 256
	if !categoryIDPattern.MatchString(c.ID) || v.ids[c.ID] || invalidName {
		return ErrInvalid.WithMessage("неверный или повторный id категории, пустое или длинное имя")
	}
	if !slugPattern.MatchString(c.Slug) || len(c.Slug) > 128 || v.slugs[c.Slug] {
		return ErrInvalid.WithMessage("неверный или повторный slug категории: " + c.ID)
	}
	if names[c.Name] {
		return ErrInvalid.WithMessage("повтор имени соседних категорий: " + c.ID)
	}
	if c.Title != "" && (strings.TrimSpace(c.Title) == "" ||
		utf8.RuneCountInString(c.Title) > 256 || c.Title == c.Name) {
		return ErrInvalid.WithMessage("неверное полное имя категории: " + c.ID)
	}
	if v.fullNames[c.FullName()] {
		return ErrInvalid.WithMessage("повтор полного имени категории: " + c.ID)
	}
	names[c.Name] = true
	v.slugs[c.Slug] = true
	v.fullNames[c.FullName()] = true
	v.ids[c.ID] = true
	if len(v.ids) > MaxCategories {
		return ErrInvalid.WithMessage("слишком много категорий")
	}
	if len(c.Children) > 0 {
		if c.Schema != "" {
			return ErrInvalid.WithMessage("у раздела не может быть схемы")
		}
	} else if _, exists := v.schemas[c.Schema]; !exists {
		return ErrInvalid.WithMessage("неизвестная схема листа: " + c.ID)
	}
	return nil
}

func (a Attribute) validate() error {
	if a.Format != "" && a.Format != "gtin" && a.Format != "isbn" {
		return ErrInvalid.WithMessage("неизвестный format атрибута " + a.Code + ": " + a.Format)
	}
	if !ValidCode(a.Code) || strings.TrimSpace(a.Name) == "" || utf8.RuneCountInString(a.Name) > 256 {
		return ErrInvalid.WithMessage("неверный код или имя атрибута")
	}
	// Карточка хранит скаляр: метаданные не должны обещать неподдерживаемый массив.
	if a.Multiple || !validOptionalText(a.DisplayName, 256) || !validOptionalText(a.Hint, 1024) ||
		utf8.RuneCountInString(a.Description) > 1024 ||
		utf8.RuneCountInString(a.DictionaryNote) > 512 || utf8.RuneCountInString(a.Example) > 256 ||
		utf8.RuneCountInString(a.RequiredReason) > 512 {
		return ErrInvalid.WithMessage("неверные пояснения или множественность атрибута")
	}
	if a.Dictionary != "" && !reference.ValidCode(a.Dictionary) {
		return ErrInvalid.WithMessage("код словаря: 1–32 символа a-z/0-9/_, первый — буква")
	}
	if a.Dictionary != "" && a.Type != "enum" && a.Type != "string" {
		return ErrInvalid.WithMessage("словарь допустим только у enum и string")
	}
	if a.DictionarySelection && a.Type != "string" {
		return ErrInvalid.WithMessage("выбор из справочника допустим только для строкового атрибута: " + a.Code)
	}
	if err := a.validateValuesMeta(); err != nil {
		return err
	}
	if err := a.validateSearchTerms(); err != nil {
		return err
	}
	switch a.Type {
	case "enum":
		if a.Dictionary == "" || len(a.Values) > 256 || a.Unit != "" {
			return ErrInvalid
		}
		seen := map[string]bool{}
		for _, v := range a.Values {
			if strings.TrimSpace(v) == "" || utf8.RuneCountInString(v) > 256 || seen[v] {
				return ErrInvalid
			}
			seen[v] = true
		}
	case "number", "string", "boolean":
		if len(a.Values) != 0 || (a.Type != "number" && a.Unit != "") || utf8.RuneCountInString(a.Unit) > 64 {
			return ErrInvalid
		}
	default:
		return ErrInvalid.WithMessage("неизвестный тип атрибута")
	}
	return nil
}

func (d Definition) validateSchemas() (map[string]Attribute, error) {
	fields := map[string]Attribute{}
	for _, a := range d.Attributes {
		if _, exists := fields[a.Code]; exists {
			return nil, ErrInvalid.WithMessage("повтор кода атрибута")
		}
		fields[a.Code] = a
	}
	for key, schema := range d.Schemas {
		if !ValidCode(key) || len(schema.Attributes) == 0 || len(schema.Attributes) > MaxSchemaAttributes ||
			schema.Extends != "" || schema.Abstract {
			return nil, ErrInvalid.WithMessage("пустая, слишком большая или неверная схема")
		}
		seen := map[string]bool{}
		for _, code := range schema.Attributes {
			if _, exists := fields[code]; !exists || seen[code] {
				return nil, ErrInvalid.WithMessage("неверная ссылка схемы " + key + ", атрибут " + code)
			}
			seen[code] = true
		}
		optional := map[string]bool{}
		for _, code := range schema.Optional {
			if !seen[code] || optional[code] {
				return nil, ErrInvalid.WithMessage("неверный optional")
			}
			optional[code] = true
		}
		if err := schema.validateIdentity(key, fields); err != nil {
			return nil, err
		}
	}
	for _, attribute := range d.Attributes {
		if err := attribute.validate(); err != nil {
			return nil, err
		}
	}
	return fields, nil
}
