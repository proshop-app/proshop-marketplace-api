package catalog

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/variantref"
)

func TestCoordinatesUseExactNumberAndDictionaryValue(t *testing.T) {
	fields := map[string]json.RawMessage{
		"model":            json.RawMessage(`"A100"`),
		"storage_capacity": json.RawMessage(`128.0`),
		"gtin":             json.RawMessage(`"4006381333931"`),
		"color":            json.RawMessage(`"Графит"`),
	}
	schema := taxonomy.CategorySchema{
		Identity: &taxonomy.SchemaIdentity{
			Model: []string{"model"},
			Axes:  []string{"storage_capacity"},
			Exact: []string{"gtin"},
		},
		Attributes: []taxonomy.SchemaAttribute{
			{Attribute: taxonomy.Attribute{Code: "model", Type: "string"}},
			{Attribute: taxonomy.Attribute{Code: "storage_capacity", Type: "number", Variant: true}},
			{Attribute: taxonomy.Attribute{Code: "gtin", Type: "string", Format: "gtin"}},
		},
	}
	models := &VariantKeys{resolver: modelBatchValues{"color": {"Чёрный": "black-id", "Графит": "graphite-id"}}}
	ctx := context.Background()
	key := models.calculate(ctx, schema, fields)
	if key != "exact:4006381333931" {
		t.Fatal(key)
	}
	pub := taxonomy.Publication{Attributes: fields}
	storage := variantref.Axis{Code: "storage_capacity", Type: "number"}
	number, _ := models.coordinate(ctx, storage, taxonomy.Attribute{}, pub)
	if number.Value != "128" || number.Kind != "number" {
		t.Fatal(number)
	}
	axis := variantref.Axis{Code: "color", Type: "enum", Dictionary: "color"}
	color := taxonomy.Attribute{FacetValuesByValue: map[string][]string{"Графит": {"Чёрный"}}}
	part, label := models.coordinate(ctx, axis, color, pub)
	if part.Kind != "dictionary" || part.Value != "graphite-id" || label != "Графит" {
		t.Fatal(part, label)
	}
	fields["color"] = json.RawMessage(`"Чёрный"`)
	part, label = models.coordinate(ctx, axis, color, pub)
	if part.Value != "black-id" || label != "Чёрный" {
		t.Fatal(part, label)
	}
}
