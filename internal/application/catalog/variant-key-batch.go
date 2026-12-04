package catalog

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/colorpalette"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

type modelBatchValues map[string]map[string]string

type modelBatchSchema struct {
	category taxonomy.CategorySchema
	tuple    tupleSchema
}

func (m *VariantKeys) forBatch(
	ctx context.Context,
	states []ports.OfferState,
	definition taxonomy.Definition,
) *VariantKeys {
	if m == nil || m.batch == nil {
		return m
	}
	requested := modelBatchRequests(states, definition)
	values := modelBatchValues{}
	// Устойчивый порядок словарей упрощает диагностику и воспроизводимость отказов.
	dictionaries := make([]string, 0, len(requested))
	for dictionary := range requested {
		dictionaries = append(dictionaries, dictionary)
	}
	sort.Strings(dictionaries)
	for _, dictionary := range dictionaries {
		texts := make([]string, 0, len(requested[dictionary]))
		for text := range requested[dictionary] {
			texts = append(texts, text)
		}
		sort.Strings(texts)
		values[dictionary] = m.resolvePage(ctx, dictionary, texts)
	}
	return &VariantKeys{resolver: values}
}

func modelBatchRequests(states []ports.OfferState, definition taxonomy.Definition) map[string]map[string]bool {
	requested := map[string]map[string]bool{}
	schemas := map[string]modelBatchSchema{}
	for _, state := range states {
		if state.Product == nil {
			continue
		}
		publication := state.Product.State().Card.Publication
		entry, found := schemas[publication.CategoryID]
		if !found {
			category, _, _ := definition.Category(publication.CategoryID)
			entry = modelBatchSchema{
				category: category,
				tuple:    axisSchema(definition, category),
			}
			schemas[publication.CategoryID] = entry
		}
		schema := entry.category
		if schema.Identity == nil {
			continue
		}
		for index, axis := range entry.tuple.axes {
			if axis.Dictionary == "" || axis.Type == "number" {
				continue
			}
			var text string
			if json.Unmarshal(publication.Attributes[axis.Code], &text) != nil {
				continue
			}
			if axis.Code == colorpalette.Dictionary {
				field := entry.tuple.fields[index]
				text, _, _ = taxonomy.VariantColor(text, "", colorpalette.Values(), field.FacetValuesByValue[text])
			}
			addModelRequest(requested, axis.Dictionary, text)
		}
		codes := append([]string{}, schema.Identity.Model...)
		codes = append(codes, schema.Identity.Axes...)
		codes = append(codes, schema.Identity.Exact...)
		for _, field := range schema.Attributes {
			if field.Dictionary == "" || field.Type == "number" || field.Format == "gtin" || field.Format == "isbn" {
				continue
			}
			if !slices.Contains(codes, field.Code) {
				continue
			}
			var text string
			if json.Unmarshal(publication.Attributes[field.Code], &text) != nil || strings.TrimSpace(text) == "" {
				continue
			}
			addModelRequest(requested, field.Dictionary, text)
		}
	}
	return requested
}

func (m *VariantKeys) resolvePage(
	ctx context.Context,
	dictionary string,
	texts []string,
) map[string]string {
	attempt, cancel := context.WithTimeout(ctx, variantResolveTimeout)
	defer cancel()
	result, err := m.batch.ResolveDictionaryBatch(attempt, dictionary, texts)
	if err != nil {
		return nil
	}
	return result
}

func (v modelBatchValues) ResolveDictionary(_ context.Context, dictionary, text string) (string, bool, error) {
	id := v[dictionary][text]
	return id, id != "", nil
}

func addModelRequest(requested map[string]map[string]bool, dictionary, text string) {
	if text == "" {
		return
	}
	if requested[dictionary] == nil {
		requested[dictionary] = map[string]bool{}
	}
	requested[dictionary][text] = true
}
