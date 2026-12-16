package fake

import (
	"context"
	"fmt"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/offerview"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Index — индекс предложений в памяти с поколениями и версиями документов.
type Index struct {
	SellersCounts   map[string]int
	ReadItemSellers func(context.Context, ports.ItemSellersQuery) (ports.ItemSellersPage, error)
	BeforeGetMany   func(context.Context, []ids.OfferID) error
	BeforeGet       func(context.Context, string) error
	BeforeGetByURL  func(context.Context, string, string) error
	Facets          []ports.Facet
	// Generations хранит версии и общее активное поколение.
	catalog.Generations
	// FailPut, если задан, возвращается из записи документов.
	FailPut error
	// PutBatches и RejectPut позволяют проверить групповые отправки и изоляцию отказа.
	PutBatches [][]ports.OfferDocument
	RejectPut  func([]ports.OfferDocument) error
}

// NewIndex — индекс без рабочего поколения.
func NewIndex() *Index {
	return &Index{}
}

// Put пишет в рабочее поколение, заводя его при первом обращении.
func (x *Index) Put(ctx context.Context, docs []ports.OfferDocument) error {
	generation, err := catalog.EnsureActive(&x.Generations, func() error {
		x.PutBatches = append(x.PutBatches, append([]ports.OfferDocument(nil), docs...))
		if x.RejectPut != nil {
			return x.RejectPut(docs)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return x.PutGeneration(ctx, generation, docs)
}

// PutGeneration пишет документы; документ с версией ниже записанной пропускается.
func (x *Index) PutGeneration(_ context.Context, generation string, docs []ports.OfferDocument) error {
	return catalog.Write(&x.Generations, generation, docs, func() error { return x.FailPut })
}

// Get — документ рабочего поколения.
func (x *Index) Get(ctx context.Context, id string) (ports.OfferDocument, bool, error) {
	if x.BeforeGet != nil {
		if err := x.BeforeGet(ctx, id); err != nil {
			return ports.OfferDocument{}, false, err
		}
	}

	var doc ports.OfferDocument
	var found bool
	catalog.Read(&x.Generations, func(documents map[string]ports.OfferDocument) {
		doc, found = findDocument(documents, id)
	})
	return doc, found, nil
}

// GetByURL читает текущий адрес из снимка рабочего поколения.
func (x *Index) GetByURL(ctx context.Context, slug, url string) (ports.OfferDocument, bool, error) {
	if x.BeforeGetByURL != nil {
		if err := x.BeforeGetByURL(ctx, slug, url); err != nil {
			return ports.OfferDocument{}, false, err
		}
	}
	var match ports.OfferDocument
	var found bool
	var err error
	catalog.Read(&x.Generations, func(documents map[string]ports.OfferDocument) {
		match, found, err = findDocumentByURL(documents, slug, url)
	})
	return match, found, err
}

func findDocumentByURL(
	documents map[string]ports.OfferDocument,
	slug, url string,
) (ports.OfferDocument, bool, error) {
	var match ports.OfferDocument
	found := false
	for _, doc := range documents {
		if doc.Tile == nil && doc.SellerSlug == slug && doc.URL == url {
			if found {
				return ports.OfferDocument{}, false, fmt.Errorf("неоднозначный адрес предложения")
			}
			found = true
			if doc.Visible {
				doc.AddressOnly = false
				match = doc
			}
		}
	}
	return match, found, nil
}

func findDocument(documents map[string]ports.OfferDocument, id string) (ports.OfferDocument, bool) {
	doc, ok := documents[id]
	if ok && !doc.AddressOnly {
		return doc, true
	}
	for _, tile := range documents {
		if tile.Tile == nil {
			continue
		}
		for _, member := range tile.Tile.Members {
			if member.ID == id {
				return member, true
			}
		}
	}
	return ports.OfferDocument{}, false
}

// Search — выдача рабочего поколения: только предложения в выдаче.
func (x *Index) Search(_ context.Context, query ports.OfferQuery) (ports.OfferPage, error) {
	var page ports.OfferPage
	catalog.Read(&x.Generations, func(documents map[string]ports.OfferDocument) {
		hits, candidates := catalog.SelectOffers(documents, func(doc ports.OfferDocument) bool {
			return matches(doc, query, "")
		})
		facets := fakeFacets(candidates, query)
		if x.Facets != nil {
			facets = x.Facets
		}
		page = catalog.OfferPage(hits, query, facets)
	})
	return page, nil
}

func matches(doc ports.OfferDocument, query ports.OfferQuery, except string) bool {
	if !doc.Listed {
		return false
	}
	if query.Text != "" && !strings.Contains(strings.ToLower(doc.Name), strings.ToLower(query.Text)) {
		return false
	}
	if except != "tenant" && len(query.TenantIDs) > 0 && !contains(query.TenantIDs, doc.TenantID) {
		return false
	}
	if except != "inStock" && (query.InStockSet || query.InStock) && doc.InStock != query.InStock {
		return false
	}
	if except != "price" && query.PriceMin != nil && doc.Price < *query.PriceMin {
		return false
	}
	if except != "price" && query.PriceMax != nil && doc.Price > *query.PriceMax {
		return false
	}
	for code, filter := range query.Attributes {
		if except != "attr."+code && !offerview.AttributeMatches(doc, code, filter) {
			return false
		}
	}
	if query.GroupID != "" && (doc.VariantsID != query.GroupID ||
		len(query.TenantIDs) != 1 || doc.TenantID != query.TenantIDs[0]) {
		return false
	}
	if query.CategoryID != "" && !contains(doc.CategoryPath, query.CategoryID) {
		return false
	}

	return true
}

func contains(items []string, value string) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}

	return false
}

// Doc — документ рабочего поколения для проверок в тестах.
func (x *Index) Doc(id string) (ports.OfferDocument, bool) {
	doc, ok, _ := x.Get(context.Background(), id)

	return doc, ok
}

// ItemCounts возвращает известные сводки по переданным номерам.
func (x *Index) ItemCounts(_ context.Context, ids []string) (map[string]int, error) {
	counts := make(map[string]int, len(ids))
	catalog.Read(&x.Generations, func(_ map[string]ports.OfferDocument) {
		for _, id := range ids {
			if n, ok := x.SellersCounts[id]; ok {
				counts[id] = n
			}
		}
	})
	return counts, nil
}
