package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/offerview"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type tileIndexDocuments struct {
	tile      ports.OfferDocument
	addresses []ports.OfferDocument
}

func productTileKey(product catalog.ProductState) string {
	if product.Card.TileKey != "" {
		return product.Card.TileKey
	}
	return string(product.ProductID)
}

func formerTileKey(id ids.ProductID) (string, bool) {
	return strings.CutPrefix(string(id), ports.TileDocumentPrefix)
}

func tileOfferID(key ports.TileKey) ids.OfferID {
	return ids.OfferID{Tenant: key.TenantID, Product: ids.ProductID(ports.TileDocumentPrefix + key.Key)}
}

func syncFormerTileTask(tenant ids.TenantID, key string, at time.Time) ports.NewTask {
	payload, _ := json.Marshal(ports.CatalogSyncPayload{TenantID: string(tenant), TileKey: key})
	digest := sha256.Sum256([]byte(key))
	return ports.NewTask{
		Kind:     ports.TaskSyncOffer,
		TenantID: tenant,
		DedupKey: ports.TaskSyncOffer + ":" + string(tenant) + "~tile~" + hex.EncodeToString(digest[:]),
		Payload:  payload,
		At:       at,
	}
}

func changedTileMembers(tiles []ports.TileState) []ports.OfferState {
	var states []ports.OfferState
	for _, tile := range tiles {
		for _, member := range tile.Members {
			if member.Changed {
				states = append(states, member.State)
			}
		}
	}
	return states
}

func (i *Indexer) indexDocuments(ctx context.Context, tiles []ports.TileState) ([]ports.OfferDocument, error) {
	definition, err := i.indexTaxonomy(ctx)
	if err != nil {
		return nil, err
	}
	changed := changedTileMembers(tiles)
	states := tileVariantStates(tiles)
	models := i.variants.forBatch(ctx, append(slices.Clone(changed), states...), definition)
	content := i.tileAxisContent(ctx, definition, states, models)
	// Ревизия плитки соответствует прочитанному снимку. Сохранение ключа
	// варианта ставит следующую задачу с новой ревизией.
	cards := make([]tileIndexDocuments, len(tiles))
	for n, tile := range tiles {
		if tile.Version > 0 {
			cards[n] = tileDocument(tile, content)
		}
	}
	ready, err := i.refreshVariantKeys(ctx, changed, definition, models)
	if err != nil {
		return nil, err
	}
	conflicts := make(map[ids.OfferID]bool, len(changed)-len(ready))
	if len(ready) != len(changed) {
		for _, state := range changed {
			conflicts[tileMemberID(state)] = true
		}
		for _, state := range ready {
			delete(conflicts, tileMemberID(state))
		}
	}
	readyCards := make([]ports.OfferDocument, 0, len(cards)+len(changed))
	for n, card := range cards {
		if card.tile.Tile != nil && !slices.ContainsFunc(tiles[n].Members, func(member ports.TileMember) bool {
			return conflicts[tileMemberID(member.State)]
		}) {
			readyCards = append(readyCards, card.tile)
			readyCards = append(readyCards, card.addresses...)
		}
	}
	return readyCards, nil
}

func tileMemberID(state ports.OfferState) ids.OfferID {
	product := state.Product.State()
	return ids.OfferID{Tenant: product.TenantID, Product: product.ProductID}
}

func tileDocument(tile ports.TileState, content map[ids.OfferID]*ports.VariantContent) tileIndexDocuments {
	members := make([]ports.OfferDocument, 0, len(tile.Members))
	var addresses []ports.OfferDocument
	updatedAt := tile.UpdatedAt
	var firstPublishedAt time.Time
	var salesCount int64
	for _, member := range tile.Members {
		if doc, ok := offerview.Document(member.State); ok {
			published := doc.FirstPublishedAt
			if !published.IsZero() && (firstPublishedAt.IsZero() || published.Before(firstPublishedAt)) {
				firstPublishedAt = published
			}
			product := member.State.Product.State()
			if !product.Deleted {
				salesCount += min(doc.SalesCount, math.MaxInt64-salesCount)
			}
			if doc.Visible {
				doc.VariantContent = content[tileMemberID(member.State)]
			}
			if member.Changed && (product.Deleted || product.Card.URL != "") {
				addresses = append(addresses, addressDocument(doc, product, member.State.Participant.Slug()))
			}
			if doc.UpdatedAt.After(updatedAt) {
				updatedAt = doc.UpdatedAt
			}
			if doc.Visible {
				members = append(members, doc)
			}
		}
	}
	key := tileOfferID(tile.Key)
	return tileIndexDocuments{
		tile: ports.OfferDocument{
			TenantID:         string(key.Tenant),
			ProductID:        string(key.Product),
			ID:               key.String(),
			Version:          tile.Version,
			Visible:          len(members) > 0,
			UpdatedAt:        updatedAt,
			FirstPublishedAt: firstPublishedAt,
			SalesCount:       salesCount,
			Tile: &ports.TileDocument{
				Key:     tile.Key.Key,
				Members: members,
			},
		},
		addresses: addresses,
	}
}

// Адрес использует версию SKU. Ушедший вариант отсутствует в снимке старой плитки.
func addressDocument(doc ports.OfferDocument, product catalog.ProductState, sellerSlug string) ports.OfferDocument {
	doc.AddressOnly = true
	if !doc.Visible && !product.Deleted {
		doc.SellerSlug = sellerSlug
		doc.URL = product.Card.URL
	}
	return doc
}
