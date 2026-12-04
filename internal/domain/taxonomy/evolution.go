package taxonomy

import "slices"

const retiredColorAttribute = "color_name"

// CheckEvolution сохраняет адреса ссылок и типы существующих динамических полей.
// Глобальные коды сохраняются даже вне схем, чтобы их нельзя было переиспользовать.
func (d Definition) CheckEvolution(old Definition) error {
	return d.checkEvolution(old, false)
}

// CheckReleaseEvolution учитывает удаление атрибута в поставке 21.
func (d Definition) CheckReleaseEvolution(old Definition, release Release) error {
	if release.Version >= 21 {
		if _, found := d.Fields()[retiredColorAttribute]; found {
			return ErrConflict.WithMessage("код выведен из таксономии: " + retiredColorAttribute)
		}
		old.Attributes = slices.DeleteFunc(slices.Clone(old.Attributes), func(field Attribute) bool {
			return field.Code == retiredColorAttribute
		})
	}
	if release.ReplaceCategories {
		return d.CheckCategoryReplacementEvolution(old)
	}
	return d.CheckEvolution(old)
}

// CheckRollbackEvolution восстанавливает сохранённый снимок последней поставки.
// Удаление строковой подсказки разрешено только этому пути; смена словаря запрещена.
func (d Definition) CheckRollbackEvolution(old Definition) error {
	if _, restored := d.Fields()[retiredColorAttribute]; restored {
		if _, current := old.Fields()[retiredColorAttribute]; !current {
			return ErrConflict.WithMessage("код выведен из таксономии: " + retiredColorAttribute)
		}
	}
	return d.checkEvolution(old, true)
}

// CheckCategoryReplacementEvolution допускает замену адресов только явной ломающей поставкой.
// Совместимость глобальных атрибутов остаётся обязательной.
func (d Definition) CheckCategoryReplacementEvolution(old Definition) error {
	old.Categories = nil
	return d.checkEvolution(old, false)
}

func (d Definition) checkEvolution(old Definition, rollback bool) error {
	previousSlugs := old.categorySlugs()
	nextSlugs := d.categorySlugs()
	owners := map[string]string{}
	for id, slug := range previousSlugs {
		if slug != "" {
			owners[slug] = id
		}
	}
	for id, slug := range nextSlugs {
		if previous := previousSlugs[id]; previous != "" && previous != slug {
			return ErrConflict.WithMessage("нельзя изменить slug категории: " + id)
		}
		if owner, exists := owners[slug]; exists && owner != id {
			return ErrConflict.WithMessage("нельзя передать slug другой категории: " + id)
		}
	}
	fields := d.Fields()
	for code, previous := range old.Fields() {
		next, ok := fields[code]
		// Строка остаётся свободной: вид нового словаря проверяет публикация.
		hintAdded := previous.Type == "string" && previous.Dictionary == "" && next.Dictionary != ""
		hintRemoved := rollback && previous.Type == "string" && previous.Dictionary != "" && next.Dictionary == ""
		if !ok || next.Type != previous.Type || next.Unit != previous.Unit ||
			(next.Dictionary != previous.Dictionary && !hintAdded && !hintRemoved) {
			return ErrConflict.WithMessage("нельзя удалить код или изменить тип, единицу, словарь: " + code)
		}
	}
	return nil
}

func (d Definition) categorySlugs() map[string]string {
	out := map[string]string{}
	var walk func([]Category)
	walk = func(categories []Category) {
		for _, category := range categories {
			out[category.ID] = category.Slug
			walk(category.Children)
		}
	}
	walk(d.Categories)
	return out
}
