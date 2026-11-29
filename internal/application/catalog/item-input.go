package catalog

import (
	"encoding/json"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func itemInput(state catalog.ProductState, previous taxonomy.ItemSelection) catalog.ItemInput {
	card := state.Card
	fields := card.Publication.Attributes
	content := catalog.ItemContent{
		Name:        card.Name,
		Description: optionalText(card.Description),
		Images:      []string{},
		CategoryID:  card.Publication.CategoryID,
		Barcodes:    []string{},
		Attributes:  catalog.ItemAttributes{},
	}
	for _, image := range append([]string{card.Image}, card.Assets...) {
		if catalog.ValidItemImage(image) && !slices.Contains(content.Images, image) {
			content.Images = append(content.Images, image)
		}
	}
	if len(content.Images) > 0 {
		content.ImageURL = &content.Images[0]
	}
	for key, raw := range fields {
		switch key {
		case "gtin", "brand", "model", "part_number":
			continue
		}
		if card.Variants != nil && slices.ContainsFunc(card.Variants.Axes, func(axis catalog.VariantAxis) bool {
			return axis.Code == key
		}) {
			continue
		}
		var value catalog.ItemAttribute
		if json.Unmarshal(raw, &value) == nil {
			content.Attributes[key] = value
		}
	}
	evidence := fields
	if card.Marketplace != nil {
		evidence = card.Marketplace.Attributes
	}
	content.Model = itemText(fields, "model")
	content.ManufacturerArticle = itemText(fields, "part_number")
	var codes []string
	if json.Unmarshal(evidence["gtin"], &codes) != nil {
		if code := itemText(evidence, "gtin"); code != nil {
			codes = []string{*code}
		}
	}
	for _, v := range codes {
		if code := catalog.ItemBarcode(v); code != "" {
			content.Barcodes = append(content.Barcodes, code)
		}
	}
	slices.Sort(content.Barcodes)
	content.Barcodes = slices.Compact(content.Barcodes)
	input := catalog.ItemInput{
		Content:           content,
		Offer:             ids.OfferID{Tenant: state.TenantID, Product: state.ProductID},
		PreviousSelection: previous,
		Root:              card.Publication.Schema,
	}
	if card.Marketplace != nil {
		input.Selection = card.Marketplace.ItemID
	}
	if brand := itemText(evidence, "brand"); brand != nil {
		input.Content.Brand = &catalog.ItemBrand{Name: *brand}
		input.BrandKey = catalog.ItemTextKey(*brand)
	}
	input.MatchKey = catalog.ItemMatchKey(input.Root, input.BrandKey, content.Model, content.ManufacturerArticle)
	return input
}

func itemText(fields map[string]json.RawMessage, key string) *string {
	var value string
	_ = json.Unmarshal(fields[key], &value)
	return optionalText(value)
}

func optionalText(value string) *string {
	value = norm.NFC.String(strings.TrimSpace(value))
	if value == "" {
		return nil
	}
	return &value
}
