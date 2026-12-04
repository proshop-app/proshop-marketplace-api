package catalog

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/variantref"
)

func TestCoordinateBeforeExactGTINAndLegacyShade(t *testing.T) {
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
	models := &VariantKeys{resolver: modelBatchValues{"color": {"Чёрный": "black-id"}}}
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
	shade, label := models.coordinate(ctx, axis, color, pub)
	if shade.Value != "black-id" || shade.Shade != "графит" || label != [2]string{"Чёрный", "Графит"} {
		t.Fatal(shade, label)
	}
	color.FacetValuesByValue["Графит"] = []string{"Чёрный", "Серый"}
	if shade, _ := models.coordinate(ctx, axis, color, pub); shade.Value != "" {
		t.Fatal(shade)
	}
}

func TestOwnVariantColorKeyPreservesShadeLabel(t *testing.T) {
	black := func(name string) string {
		return variantref.ColorChoiceKey("Чёрный", normalizedAxisText(name))
	}
	if black("  Сине\u0308й   графит ") != black("синёй графит") || black("Графит") == black("Угольный") {
		t.Fatal("неверное сравнение цветов")
	}
}
