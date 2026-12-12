package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	catalogview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/view"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/internal/testutil/catalogfixture"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func TestSeparateVariantRequestAndCardReference(t *testing.T) {
	store, index := fake.NewStore(), fake.NewIndex()
	// Значения идут в порядке справочника, даже когда позиции продавца отличаются.
	store.SeedTaxonomy(taxonomy.Definition{
		Attributes: []taxonomy.Attribute{
			{
				Code:       "size",
				Name:       "Размер",
				Type:       "enum",
				Values:     []string{"S", "M"},
				ValuesMeta: map[string]taxonomy.ValueMeta{"M": {SecondaryLabel: "48"}},
			},
		},
		Schemas:    map[string]taxonomy.Schema{"schema": {Attributes: []string{"size"}}},
		Categories: []taxonomy.Category{{ID: "category", Schema: "schema"}},
	})
	axis := catalog.VariantAxis{
		Key:   "platform.size",
		Code:  "size",
		Name:  "Размер",
		Value: "M",
	}
	doc := ports.OfferDocument{
		ID:         "seller~m",
		ProductID:  "m",
		TenantID:   "seller",
		CategoryID: "category",
		Visible:    true,
		VariantsID: "group",
		Variants: &catalog.Variants{
			GroupID: "group",
			Axes:    []catalog.VariantAxis{axis},
		},
		Price:     money.FromKopecks(12000).Kopecks(),
		BasePrice: money.FromKopecks(12345).Kopecks(),
	}
	axis.Value = "S"
	small := doc
	small.ID, small.ProductID = "seller~s", "s"
	small.Variants = &catalog.Variants{
		GroupID:  "group",
		Position: 1,
		Axes:     []catalog.VariantAxis{axis},
	}
	if err := index.Put(context.Background(), []ports.OfferDocument{doc, small}); err != nil {
		t.Fatal(err)
	}
	handler := Handlers{
		queries: catalogfixture.NewCatalogQueries(store, index, fake.NewPlatform(), nil, nil, nil),
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/catalog/variants/seller/group", nil)
	request.SetPathValue("tenantId", "seller")
	request.SetPathValue("groupId", "group")
	response := httptest.NewRecorder()
	handler.variants(response, request)
	if response.Code != http.StatusOK {
		t.Fatal(response.Code, response.Body.String())
	}
	body := response.Body.String()
	for _, expected := range []string{
		`"values":[{"code":"size","value":"S"},{"code":"size","value":"M","meta":{"secondaryLabel":"48"}}]`,
		`"price":120`,
		`"basePrice":123.45`,
		`"attrs":[{"code":"size","value":"M","meta":{"secondaryLabel":"48"}}]`,
		`"id":"seller~s"`,
		`"inStock":false`,
	} {
		if !strings.Contains(body, expected) {
			t.Fatalf("нет %s: %s", expected, body)
		}
	}
	card, err := json.Marshal(catalogview.OfferDetail(doc, &appcatalog.TaxonomyPresentation{}))
	if err != nil || !strings.Contains(string(card), `"variants":{"groupId":"group"}`) {
		t.Fatalf("карточка содержит только ссылку: %s %v", card, err)
	}
	if !slices.ContainsFunc(endpoints, func(route httpkit.Endpoint[Handlers]) bool {
		return route.Path == "/api/v1/catalog/variants/{tenantId}/{groupId}" &&
			route.Method == http.MethodGet && route.Money.Required(route.Method)
	}) {
		t.Fatal("маршрут обязан соблюдать денежный контракт")
	}
}
