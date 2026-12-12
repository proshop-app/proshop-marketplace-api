package searchapi

import (
	"bytes"
	"encoding/json"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

func toTileDocument(doc ports.OfferDocument) (offerDocument, error) {
	tile, err := encodeTile(doc.Tile)
	if err != nil {
		return offerDocument{}, err
	}
	return offerDocument{
		TenantID:         doc.TenantID,
		SellerSlug:       doc.SellerSlug,
		ProductID:        doc.ProductID,
		Version:          doc.Version,
		Visible:          len(tile.Members) > 0,
		UpdatedAt:        doc.UpdatedAt.UTC(),
		FirstPublishedAt: doc.FirstPublishedAt.UTC(),
		SalesCount:       doc.SalesCount,
		Tile:             tile,
	}, nil
}

func encodeTile(doc *ports.TileDocument) (*tileDocument, error) {
	tile := &tileDocument{
		Key:     doc.Key,
		Members: make([]map[string]json.RawMessage, 0, len(doc.Members)),
	}
	for _, member := range doc.Members {
		// Описание, галерея и данные копирования нужны только в карточке SKU.
		member.Description = ""
		member.Assets = nil
		if member.VariantContent != nil {
			content := *member.VariantContent
			content.AllowContentCopy = false
			content.Images = nil
			content.Barcodes = nil
			member.VariantContent = &content
		}
		wire, err := toDocument(member)
		if err != nil {
			return nil, err
		}
		data, err := json.Marshal(wire)
		if err != nil {
			return nil, ErrInvalid.Wrap(err)
		}
		var values map[string]json.RawMessage
		if err := json.Unmarshal(data, &values); err != nil {
			return nil, ErrInvalid.Wrap(err)
		}
		if tile.Base == nil {
			tile.Base = values
			tile.Members = append(tile.Members, map[string]json.RawMessage{})
			continue
		}
		for field, base := range tile.Base {
			value, ok := values[field]
			if !ok {
				values[field] = json.RawMessage("null")
			} else if bytes.Equal(value, base) {
				delete(values, field)
			}
		}
		tile.Members = append(tile.Members, values)
	}
	return tile, nil
}
