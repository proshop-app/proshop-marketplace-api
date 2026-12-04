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

func itemInput(
	state catalog.ProductState, previous taxonomy.ItemSelection, storage catalog.ImageStorageOrigin,
) catalog.ItemInput {
	card := state.Card
	fields := card.Publication.Attributes
	content := catalog.ItemContent{
		Name:        card.Name,
		Description: optionalText(card.Description),
		ItemGallery: storage.Gallery(card.Image, card.Assets),
		CategoryID:  card.Publication.CategoryID,
		Barcodes:    []string{},
		Attributes:  catalog.ItemAttributes{},
	}
	for key, raw := range fields {
		switch key {
		case "gtin", "brand", "model", "part_number", taxonomy.ColorName:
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
	content.Model = itemText(fields, "model")
	content.ManufacturerArticle = itemText(fields, "part_number")
	content.Barcodes = itemBarcodes(card)
	input := catalog.ItemInput{
		Content:           content,
		Offer:             ids.OfferID{Tenant: state.TenantID, Product: state.ProductID},
		PreviousSelection: previous,
		Root:              card.Publication.Schema,
	}
	if card.Marketplace != nil {
		input.Selection = card.Marketplace.ItemID
	}
	if brand := itemText(itemEvidence(card), "brand"); brand != nil {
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

func itemBarcodes(card catalog.Card) []string {
	barcodes := []string{}
	evidence := itemEvidence(card)
	var codes []string
	if json.Unmarshal(evidence["gtin"], &codes) != nil {
		if code := itemText(evidence, "gtin"); code != nil {
			codes = []string{*code}
		}
	}
	for _, v := range codes {
		if code := catalog.ItemBarcode(v); code != "" {
			barcodes = append(barcodes, code)
		}
	}
	slices.Sort(barcodes)
	barcodes = slices.Compact(barcodes)
	return barcodes
}

func itemEvidence(card catalog.Card) map[string]json.RawMessage {
	if card.Marketplace != nil {
		return card.Marketplace.Attributes
	}
	return card.Publication.Attributes
}
