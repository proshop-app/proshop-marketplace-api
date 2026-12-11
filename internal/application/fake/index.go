package fake

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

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
	mu              sync.Mutex
	generations     map[string]map[string]ports.OfferDocument
	active          string
	counter         int
	// FailPut, если задан, возвращается из записи документов.
	FailPut error
	// PutBatches и RejectPut позволяют проверить групповые отправки и изоляцию отказа.
	PutBatches [][]ports.OfferDocument
	RejectPut  func([]ports.OfferDocument) error
}

// NewIndex — индекс без рабочего поколения.
func NewIndex() *Index {
	return &Index{
		generations: map[string]map[string]ports.OfferDocument{},
	}
}

// Exists — рабочее поколение заведено.
func (x *Index) Exists(context.Context) (bool, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	return x.active != "", nil
}

// Put пишет в рабочее поколение, заводя его при первом обращении.
func (x *Index) Put(ctx context.Context, docs []ports.OfferDocument) error {
	x.mu.Lock()
	x.PutBatches = append(x.PutBatches, append([]ports.OfferDocument(nil), docs...))
	if x.RejectPut != nil {
		if err := x.RejectPut(docs); err != nil {
			x.mu.Unlock()
			return err
		}
	}
	if x.active == "" {
		x.counter++
		x.active = fmt.Sprintf("gen-%d", x.counter)
		x.generations[x.active] = map[string]ports.OfferDocument{}
	}
	active := x.active
	x.mu.Unlock()

	return x.PutGeneration(ctx, active, docs)
}

// PutGeneration пишет документы; документ с версией ниже записанной пропускается.
func (x *Index) PutGeneration(_ context.Context, generation string, docs []ports.OfferDocument) error {
	x.mu.Lock()
	defer x.mu.Unlock()

	if x.FailPut != nil {
		return x.FailPut
	}

	target, ok := x.generations[generation]
	if !ok {
		return fmt.Errorf("нет поколения %s", generation)
	}

	for _, doc := range docs {
		if stored, ok := target[doc.ID]; ok && stored.Version > doc.Version {
			continue
		}

		target[doc.ID] = doc
	}

	return nil
}

// Get — документ рабочего поколения.
func (x *Index) Get(ctx context.Context, id string) (ports.OfferDocument, bool, error) {
	if x.BeforeGet != nil {
		if err := x.BeforeGet(ctx, id); err != nil {
			return ports.OfferDocument{}, false, err
		}
	}

	x.mu.Lock()
	defer x.mu.Unlock()

	doc, found := x.getLocked(id)
	return doc, found, nil
}

// GetByURL читает текущий адрес из снимка рабочего поколения.
func (x *Index) GetByURL(ctx context.Context, slug, url string) (ports.OfferDocument, bool, error) {
	if x.BeforeGetByURL != nil {
		if err := x.BeforeGetByURL(ctx, slug, url); err != nil {
			return ports.OfferDocument{}, false, err
		}
	}
	x.mu.Lock()
	defer x.mu.Unlock()

	for _, doc := range x.generations[x.active] {
		if doc.Tile == nil {
			if doc.SellerSlug == slug && doc.URL == url {
				return doc, true, nil
			}
			continue
		}
		for _, member := range doc.Tile.Members {
			if member.SellerSlug == slug && member.URL == url {
				return member, true, nil
			}
		}
		if doc.SellerSlug == slug && slices.Contains(doc.Tile.HiddenURLs, url) {
			return ports.OfferDocument{}, true, nil
		}
	}
	return ports.OfferDocument{}, false, nil
}

func (x *Index) getLocked(id string) (ports.OfferDocument, bool) {
	doc, ok := x.generations[x.active][id]
	if ok {
		return doc, true
	}
	for _, tile := range x.generations[x.active] {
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
	x.mu.Lock()
	defer x.mu.Unlock()

	var hits, candidates []ports.OfferDocument

	for _, doc := range x.generations[x.active] {
		members := []ports.OfferDocument{doc}
		if doc.Tile != nil {
			members = doc.Tile.Members
		}
		var matched []ports.OfferDocument
		for _, member := range members {
			if member.TileKey != "" {
				member.Listed = true
			}
			if matches(member, query, "") {
				matched = append(matched, member)
			}
		}
		if len(members) > 0 {
			candidates = append(candidates, members[0])
		}
		if len(matched) > 0 {
			sort.SliceStable(matched, func(i, j int) bool { return matched[i].Price < matched[j].Price })
			hits = append(hits, matched[0])
		}
	}

	sort.Slice(hits, func(i, j int) bool {
		switch query.Sort {
		case ports.SortPriceAsc:
			if hits[i].Price != hits[j].Price {
				return hits[i].Price < hits[j].Price
			}
		case ports.SortPriceDesc:
			if hits[i].Price != hits[j].Price {
				return hits[i].Price > hits[j].Price
			}
		case ports.SortRating:
			a, b := hits[i].Rating, hits[j].Rating
			if (a == nil) != (b == nil) {
				return a != nil
			}
			if a != nil && b != nil && a.Value != b.Value {
				return a.Value > b.Value
			}
			if a != nil && b != nil && a.Count != b.Count {
				return a.Count > b.Count
			}
		case ports.SortNewest:
			if !hits[i].UpdatedAt.Equal(hits[j].UpdatedAt) {
				return hits[i].UpdatedAt.After(hits[j].UpdatedAt)
			}
		}

		return hits[i].ID < hits[j].ID
	})
	page := ports.OfferPage{Facets: fakeFacets(candidates, query), Total: len(hits), TotalRelation: "eq"}
	if x.Facets != nil {
		page.Facets = x.Facets
	}
	for i := query.Offset; i < len(hits) && len(page.Items) < query.Limit; i++ {
		page.Items = append(page.Items, hits[i])
	}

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
		if except != "attr."+code && !documentAttributeMatches(doc, code, filter) {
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

// NewGeneration заводит пустое поколение.
func (x *Index) NewGeneration(context.Context) (string, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	x.counter++
	name := fmt.Sprintf("gen-%d", x.counter)
	x.generations[name] = map[string]ports.OfferDocument{}

	return name, nil
}

// Activate делает поколение рабочим и удаляет прежние.
func (x *Index) Activate(_ context.Context, generation string) error {
	x.mu.Lock()
	defer x.mu.Unlock()

	if _, ok := x.generations[generation]; !ok {
		return fmt.Errorf("нет поколения %s", generation)
	}

	for name := range x.generations {
		if name != generation {
			delete(x.generations, name)
		}
	}

	x.active = generation

	return nil
}

// Doc — документ рабочего поколения для проверок в тестах.
func (x *Index) Doc(id string) (ports.OfferDocument, bool) {
	doc, ok, _ := x.Get(context.Background(), id)

	return doc, ok
}

// Active — имя рабочего поколения.
func (x *Index) Active() string {
	x.mu.Lock()
	defer x.mu.Unlock()

	return x.active
}

// NeedsRebuild не требует фонового переноса у индекса в памяти.
func (x *Index) NeedsRebuild(context.Context) (bool, error) {
	return false, nil
}

// ItemCounts возвращает известные сводки по переданным номерам.
func (x *Index) ItemCounts(_ context.Context, ids []string) (map[string]int, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	counts := make(map[string]int, len(ids))
	for _, id := range ids {
		if n, ok := x.SellersCounts[id]; ok {
			counts[id] = n
		}
	}
	return counts, nil
}
