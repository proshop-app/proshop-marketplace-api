package catalog

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/colorpalette"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/variantref"
)

type tupleSchema struct {
	axes   []variantref.Axis
	fields []taxonomy.Attribute
	scope  string
}

func axisSchema(definition taxonomy.Definition, schema taxonomy.CategorySchema) tupleSchema {
	var spec tupleSchema
	if schema.Identity == nil || len(schema.Identity.Axes) == 0 {
		return spec
	}
	for _, code := range schema.Identity.Axes {
		index := slices.IndexFunc(schema.Attributes, func(field taxonomy.SchemaAttribute) bool {
			return field.Code == code
		})
		if index == -1 {
			return tupleSchema{}
		}
		field := schema.Attributes[index].Attribute
		if !field.Variant || field.Multiple || !slices.Contains([]string{"string", "enum", "number"}, field.Type) {
			return tupleSchema{}
		}
		dictionary := field.Dictionary
		if field.Type == "string" {
			sources := definition.HintDictionaries(schema.ID, code)
			switch len(sources) {
			case 0:
				dictionary = ""
			case 1:
				dictionary = sources[0]
			default:
				return tupleSchema{}
			}
		}
		spec.fields = append(spec.fields, field)
		spec.axes = append(spec.axes, variantref.Axis{
			Code:       code,
			Type:       field.Type,
			Unit:       field.Unit,
			Dictionary: dictionary,
		})
	}
	spec.scope = variantref.Scope(spec.axes)
	return spec
}

func (m *VariantKeys) axisContent(
	ctx context.Context, spec tupleSchema, state ports.OfferState, origin catalog.ImageStorageOrigin,
) *ports.VariantContent {
	product := state.Product.State()
	publication := product.Card.Publication
	parts := make([]variantref.Coordinate, 0, len(spec.axes))
	labels := make([][2]string, 0, len(spec.axes))
	for i, axis := range spec.axes {
		part, label := m.coordinate(ctx, axis, spec.fields[i], publication)
		if part.Value == "" {
			return nil
		}
		parts = append(parts, part)
		labels = append(labels, label)
	}
	tuple, _ := json.Marshal(parts)
	labelJSON, _ := json.Marshal(labels)
	if len(tuple) > variantref.MaxTupleBytes || len(labelJSON) > variantref.MaxTupleBytes {
		return nil
	}
	input := ports.VariantContent{
		AxisTuple:     string(tuple),
		AxisScope:     spec.scope,
		AxisLabels:    string(labelJSON),
		SourceVersion: product.Version,
		Barcodes:      itemBarcodes(product.Card),
	}
	if state.Participant.State().AllowContentCopy {
		input.AllowContentCopy = true
		input.Images = origin.Gallery(product.Card.Image, product.Card.Assets).Images
	}
	return &input
}

func (m *VariantKeys) coordinate(
	ctx context.Context, axis variantref.Axis, field taxonomy.Attribute, pub taxonomy.Publication,
) (variantref.Coordinate, [2]string) {
	part := variantref.Coordinate{
		Code: axis.Code,
		Kind: axis.Type,
	}
	raw := pub.Attributes[axis.Code]
	if axis.Type == "number" {
		part.Value = catalog.IdentityNumber(string(raw))
		return part, [2]string{part.Value, ""}
	}
	var name string
	if json.Unmarshal(raw, &name) != nil || strings.TrimSpace(name) == "" {
		return part, [2]string{}
	}
	var shade string
	if axis.Code == colorpalette.Dictionary {
		shade, _ = taxonomy.ReadColorName(pub.Attributes[taxonomy.ColorName])
		var valid bool
		name, shade, valid = taxonomy.VariantColor(name, shade, colorpalette.Values(), field.FacetValuesByValue[name])
		if !valid {
			return part, [2]string{}
		}
		part.Kind = "color"
		part.Shade = normalizedAxisText(shade)
	}
	switch {
	case axis.Dictionary != "":
		part.Value = m.resolve(ctx, axis.Dictionary, name)
		if axis.Code != colorpalette.Dictionary {
			part.Kind = "dictionary"
		}
	case axis.Type == "enum":
		if slices.Contains(field.Values, name) {
			part.Value = name
		}
	default:
		part.Value = normalizedAxisText(name)
	}
	return part, [2]string{name, shade}
}

func normalizedAxisText(name string) string {
	return norm.NFC.String(cases.Fold().String(norm.NFC.String(strings.Join(strings.Fields(name), " "))))
}

func tileVariantStates(tiles []ports.TileState) []ports.OfferState {
	var states []ports.OfferState
	for _, tile := range tiles {
		for _, member := range tile.Members {
			if member.State.Product != nil && member.State.Participant != nil && member.State.ItemID != nil {
				states = append(states, member.State)
			}
		}
	}
	return states
}

func (i *Indexer) tileAxisContent(
	ctx context.Context, definition taxonomy.Definition, states []ports.OfferState, models *VariantKeys,
) map[ids.OfferID]*ports.VariantContent {
	result := make(map[ids.OfferID]*ports.VariantContent)
	specs := map[string]tupleSchema{}
	for _, state := range states {
		category := state.Product.State().Card.Publication.CategoryID
		spec, found := specs[category]
		if !found {
			schema, _, _ := definition.Category(category)
			spec = axisSchema(definition, schema)
			specs[category] = spec
		}
		if spec.scope != "" {
			result[tileMemberID(state)] = models.axisContent(ctx, spec, state, i.images)
		}
	}
	return result
}
