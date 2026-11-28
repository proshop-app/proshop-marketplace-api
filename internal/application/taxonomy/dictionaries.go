package taxonomy

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/colorpalette"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

type dictionaryValue struct {
	canonical string
	order     int
}

type dictionaryMetadata struct {
	Order int `json:"order"`
}

type resolvedDictionary struct {
	kind   reference.Kind
	values []string
}

// resolveDictionaries фиксирует значения реестра в снимке перед его публикацией.
func resolveDictionaries(ctx context.Context, registry ports.TaxonomyDictionaries, d *taxonomy.Definition) error {
	dictionaries, palette, err := loadDictionaries(ctx, registry, d)
	if err != nil {
		return err
	}
	// Копия не позволяет менять входную поставку через общий backing array.
	d.Attributes = append([]taxonomy.Attribute(nil), d.Attributes...)
	for i := range d.Attributes {
		attribute := &d.Attributes[i]
		if err := resolveAttributeValues(attribute, dictionaries[attribute.Dictionary], palette); err != nil {
			return err
		}
	}
	for _, binding := range d.DictionaryBindings {
		for _, code := range binding.Dictionaries {
			if dictionaries[code].kind != reference.KindOpen {
				return taxonomy.ErrInvalid.WithMessage("источник подсказок должен быть open: " + code)
			}
		}
	}
	return d.Validate()
}

func loadDictionaries(
	ctx context.Context,
	registry ports.TaxonomyDictionaries,
	d *taxonomy.Definition,
) (map[string]resolvedDictionary, map[string]json.RawMessage, error) {
	codes := sortedDictionaryCodes(*d)
	selected := map[string]bool{}
	for _, code := range d.SelectionDictionaries() {
		selected[code] = true
	}
	d.SelectionValues = nil
	if len(selected) > 0 {
		d.SelectionValues = make(map[string]taxonomy.DictionaryValues, len(selected))
	}
	dictionaries := make(map[string]resolvedDictionary, len(codes))
	palette := map[string]json.RawMessage{}
	for _, code := range codes {
		kind, err := lockDictionaryKind(ctx, registry, code)
		if err != nil {
			return nil, nil, err
		}
		if selected[code] {
			values, err := loadSelectionValues(ctx, registry, code)
			if err != nil {
				return nil, nil, err
			}
			d.SelectionValues[code] = values
		}
		dictionary := resolvedDictionary{kind: kind}
		if kind == reference.KindClosed {
			dictionary.values, err = loadClosedValues(ctx, registry, code, palette)
			if err != nil {
				return nil, nil, err
			}
		}
		dictionaries[code] = dictionary
	}
	return dictionaries, palette, nil
}

// sortedDictionaryCodes задаёт единый порядок блокировок для разных схем.
func sortedDictionaryCodes(d taxonomy.Definition) []string {
	codes := map[string]bool{}
	for _, attribute := range d.Attributes {
		if attribute.Dictionary != "" {
			codes[attribute.Dictionary] = true
		}
	}
	for _, binding := range d.DictionaryBindings {
		for _, code := range binding.Dictionaries {
			codes[code] = true
		}
	}
	sorted := make([]string, 0, len(codes))
	for code := range codes {
		sorted = append(sorted, code)
	}
	sort.Strings(sorted)
	return sorted
}

func lockDictionaryKind(
	ctx context.Context,
	registry ports.TaxonomyDictionaries,
	code string,
) (reference.Kind, error) {
	dictionary, err := registry.LockDictionary(ctx, code)
	if err != nil {
		if errs.CodeOf(err) == errs.NotFound {
			return "", taxonomy.ErrInvalid.WithMessage("словарь не существует: " + code).Wrap(err)
		}
		return "", err
	}
	if dictionary == nil {
		return "", taxonomy.ErrInvalid.WithMessage("словарь не существует: " + code)
	}
	return dictionary.State().Kind, nil
}

func loadClosedValues(
	ctx context.Context,
	registry ports.TaxonomyDictionaries,
	code string,
	palette map[string]json.RawMessage,
) ([]string, error) {
	entries, err := registry.AllEntries(ctx, code)
	if err != nil {
		return nil, err
	}
	ordered := []dictionaryValue{}
	for _, entry := range entries {
		state := entry.State()
		if state.Status != reference.StatusConfirmed {
			continue
		}
		if code == colorpalette.Dictionary {
			palette[state.CanonicalName] = state.Metadata
		}
		var metadata dictionaryMetadata
		if err := json.Unmarshal(state.Metadata, &metadata); err != nil {
			return nil, taxonomy.ErrInvalid.WithMessage("неверный порядок значений словаря: " + code).Wrap(err)
		}
		ordered = append(ordered, dictionaryValue{canonical: state.CanonicalName, order: metadata.Order})
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].order != ordered[j].order {
			return ordered[i].order < ordered[j].order
		}
		return ordered[i].canonical < ordered[j].canonical
	})
	var values []string
	for _, value := range ordered {
		values = append(values, value.canonical)
	}
	return values, nil
}

func resolveAttributeValues(
	a *taxonomy.Attribute,
	dictionary resolvedDictionary,
	palette map[string]json.RawMessage,
) error {
	a.Values = nil
	a.FacetOptions = nil
	a.FacetValuesByValue = nil
	if a.Dictionary == "" {
		return nil
	}
	expected := reference.KindOpen
	if a.Type == "enum" {
		expected = reference.KindClosed
	}
	if dictionary.kind != expected {
		return taxonomy.ErrInvalid.WithMessage("неверный вид словаря: " + a.Dictionary)
	}
	if expected != reference.KindClosed {
		return nil
	}
	a.Values = dictionary.values
	if len(a.Values) == 0 {
		return taxonomy.ErrInvalid.WithMessage("нет подтверждённых значений: " + a.Dictionary)
	}
	if a.Dictionary != colorpalette.Dictionary {
		return nil
	}

	samples := make(map[string]bool, len(a.ValuesMeta))
	for value, sample := range a.ValuesMeta {
		samples[value] = sample.Hex != "" || sample.Swatch != ""
	}
	options, byValue, err := colorpalette.Resolve(palette, samples)
	if err != nil {
		message := err.Error()
		if typed, ok := errs.As(err); ok {
			message = typed.Message()
		}
		return taxonomy.ErrInvalid.WithMessage(message).Wrap(err)
	}
	a.FacetOptions, a.FacetValuesByValue = options, byValue
	return nil
}
