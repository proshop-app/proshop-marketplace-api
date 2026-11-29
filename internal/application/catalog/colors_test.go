package catalog_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/testutil/catalogfixture"

	"github.com/proshop-app/proshop-marketplace/internal/application/offerview"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	apptaxonomy "github.com/proshop-app/proshop-marketplace/internal/application/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/domain/colorpalette"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type colorCatalog struct {
	store                 *fake.Store
	clock                 *fake.Clock
	registry              *appreference.Service
	meta                  map[string]taxonomy.ValueMeta
	candidate, legacy     appreference.EntryResult
	shades                []string
	definition, published taxonomy.Definition
	service               *apptaxonomy.Service
}

func newColorCatalog(t *testing.T) *colorCatalog {
	ctx := context.Background()
	store := fake.NewStore()
	clock := fake.NewClock(time.Now())
	registry := appreference.NewService(store, clock, &fake.IDs{}, &fake.Publisher{}, appreference.Config{})
	store.SeedReferenceDictionary(reference.DictionaryState{
		Code:       "color",
		Kind:       reference.KindClosed,
		AliasKinds: reference.AliasKinds,
		Limits:     reference.DefaultLimits(),
	})
	meta := map[string]taxonomy.ValueMeta{}
	create := func(name string, status reference.Status, metadata string) appreference.EntryResult {
		t.Helper()
		result, err := registry.Create(ctx, appreference.CreateCommand{
			Dictionary: "color",
			Name:       name,
			Status:     status,
			Metadata:   json.RawMessage(metadata),
		})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	for _, value := range colorpalette.Values() {
		create(value, reference.StatusConfirmed, `{}`)
		meta[value] = taxonomy.ValueMeta{Hex: "#FFFFFF"}
	}
	shades := []string{"Хаки", "Оливковый", "Мятный", "Лайм", "Сине-зелёный"}
	for _, shade := range shades {
		metadata := `{"baseColors":["Зелёный"]}`
		if shade == "Сине-зелёный" {
			metadata = `{"baseColors":["Синий","Зелёный"]}`
		}
		result := create(shade, reference.StatusConfirmed, metadata)
		if shade == "Хаки" {
			if _, err := registry.AddAlias(ctx, appreference.AddAliasCommand{
				Dictionary: "color",
				EntryID:    result.Entry.ID,
				Alias:      appreference.AliasSpec{Text: "Вариант"},
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	candidate := create("Кандидат", reference.StatusCandidate, `{}`)
	legacy := create("Оттенок", reference.StatusCandidate, `{}`)
	// Имитируем состояние, подтверждённое до введения обязательной привязки.
	err := store.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		entries, err := tx.Reference().Entries(ctx, "color", []ids.UUID{legacy.Entry.ID})
		if err != nil {
			return err
		}
		entry := entries[0]
		if _, err := entry.ChangeStatus(reference.StatusConfirmed, clock.Now()); err != nil {
			return err
		}
		entry.Bump(clock.Now())
		return tx.Reference().Save(ctx, []*reference.Entry{entry}, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	return &colorCatalog{
		store:     store,
		clock:     clock,
		registry:  registry,
		meta:      meta,
		candidate: candidate,
		legacy:    legacy,
		shades:    shades,
	}
}

func (f *colorCatalog) publish(t *testing.T) {
	ctx := context.Background()
	store, clock, candidate := f.store, f.clock, f.candidate
	field := taxonomy.Attribute{
		Code:       "color",
		Name:       "Цвет",
		Type:       "enum",
		Dictionary: "color",
		Facet:      true,
		ValuesMeta: f.meta,
	}
	definition := taxonomy.Definition{
		Version:    1,
		Attributes: []taxonomy.Attribute{field},
		Schemas:    map[string]taxonomy.Schema{"s1": {Attributes: []string{"color"}}},
		Categories: []taxonomy.Category{{ID: "c1", Slug: "c1", Name: "Категория", Schema: "s1"}},
	}
	seedSeller(store, "t1", participant.TenantActive, true)
	store.SeedTaxonomy(definition)
	service := apptaxonomy.NewService(store, clock, nil)
	input := definition
	input.Attributes = append([]taxonomy.Attribute(nil), definition.Attributes...)
	input.Attributes[0].Values = []string{"подмена"}
	input.Attributes[0].FacetOptions = []string{"подмена"}
	input.Attributes[0].FacetValuesByValue = map[string][]string{"подмена": {"подмена"}}
	input.Attributes[0].ValuesMeta = maps.Clone(field.ValuesMeta)
	delete(input.Attributes[0].ValuesMeta, "Белый")
	_, publicationErr := service.LoadPart(ctx, "attributes", input, 1)
	if typed, ok := errs.As(publicationErr); !ok || typed.Key() != "taxonomy.invalid" ||
		typed.Message() != "нет образца значения фасета: Белый" {
		t.Fatalf("отказ публикации потерял контекст или причину: %v", publicationErr)
	}
	input.Attributes[0].ValuesMeta = field.ValuesMeta
	if _, err := service.LoadPart(ctx, "attributes", input, 1); err != nil {
		t.Fatal(err)
	}
	published, _ := service.Current(ctx)
	color := published.Fields()["color"]
	if len(color.FacetOptions) != 18 || !reflect.DeepEqual(color.FacetOptions, colorpalette.Values()) {
		t.Fatalf("неверная палитра: %v", color.FacetOptions)
	}
	if _, ok := color.FacetValuesByValue["Оттенок"]; ok {
		t.Fatal("непривязанное значение получило фасет")
	}
	for _, value := range []string{"Произвольный", "Вариант", candidate.Entry.CanonicalName} {
		raw, _ := json.Marshal(value)
		result := published.Check(&taxonomy.Card{
			CategoryID: "c1",
			Published:  true,
			Attributes: map[string]json.RawMessage{"color": raw},
		})
		if result.Published || len(result.Issues) == 0 || result.Issues[0].Code != "taxonomy.enum_value" {
			t.Fatalf("незакрытый enum: %s %+v", value, result)
		}
	}
	f.definition, f.published, f.service = definition, published, service
}

func (f *colorCatalog) put(t *testing.T, index *fake.Index, product ids.ProductID, shade string) {
	ctx := context.Background()
	store, clock := f.store, f.clock
	projector := appcatalog.NewProjector(store, clock, nil, "https://bucket.example")
	t.Helper()
	seedProduct(store, "t1", product)
	event := snapshot("t1", product, 2, clock.Now())
	raw, _ := json.Marshal(shade)
	event.Card.Marketplace = &taxonomy.Card{
		CategoryID: "c1",
		Published:  true,
		Attributes: map[string]json.RawMessage{"color": raw},
	}
	if err := projector.ApplyProduct(ctx, productEvent(string(product), event)); err != nil {
		t.Fatal(err)
	}
	if err := store.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		state, err := tx.Offers().Offer(ctx, "t1", product)
		if err != nil {
			return err
		}
		doc, ok := offerview.Document(state)
		if !ok || !doc.Listed || string(doc.Attributes["color"]) != string(raw) {
			t.Fatalf("неверная проекция: %+v", doc)
		}
		if shade == "Оттенок" && len(doc.AttributeFacetValues["color"]) != 0 {
			t.Fatal("непривязанный оттенок получил значения фасета")
		}
		return index.Put(ctx, []ports.OfferDocument{doc})
	}); err != nil {
		t.Fatal(err)
	}
}

func TestColorRegistryPublicationDocumentAndSearch(t *testing.T) {
	f := newColorCatalog(t)
	f.publish(t)
	ctx := context.Background()
	index := fake.NewIndex()
	for i, shade := range f.shades {
		f.put(t, index, ids.ProductID(fmt.Sprintf("p%d", i)), shade)
	}
	queries := catalogfixture.NewCatalogQueries(f.store, index, fake.NewPlatform(), nil, nil, f.clock)
	query := ports.OfferQuery{Attributes: map[string]ports.AttributeFilter{"color": {Values: []string{"Зелёный"}}}}
	page, err := queries.Search(ctx, query)
	if err != nil || page.Total != 5 {
		t.Fatalf("зелёный не нашёл пять оттенков: %+v %v", page, err)
	}
	// Образец значения приходит в самом фасете: витрине не нужны схема категории и справочник атрибутов.
	white := taxonomy.ValueMeta{Hex: "#FFFFFF"}
	want := []ports.FacetBucket{{Value: "Зелёный", Count: 5, Meta: &white}, {Value: "Синий", Count: 1, Meta: &white}}
	if got := findFacet(t, page.Facets, "attr.color"); !reflect.DeepEqual(got.Values, want) || got.Count != 5 {
		t.Fatalf("неверный фасет: %+v", got)
	}
	f.put(t, index, "p5", "Оттенок")
	page, err = queries.Search(ctx, ports.OfferQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 6 {
		t.Fatalf("непривязанный оттенок пропал из выдачи: %+v", page)
	}
	if got := findFacet(t, page.Facets, "attr.color"); !reflect.DeepEqual(got.Values, want) {
		t.Fatalf("непривязанный оттенок попал в фасет: %+v", got)
	}
	page, err = queries.Search(ctx, ports.OfferQuery{
		Attributes: map[string]ports.AttributeFilter{"color": {Values: colorpalette.Values()}},
	})
	if err != nil || page.Total != 5 {
		t.Fatalf("непривязанный оттенок попал в отбор: %+v %v", page, err)
	}
}

func TestColorRegistryRevalidation(t *testing.T) {
	f := newColorCatalog(t)
	f.publish(t)
	ctx := context.Background()
	index := fake.NewIndex()
	f.put(t, index, "p5", "Оттенок")
	store, registry, legacy := f.store, f.registry, f.legacy
	published, service, definition := f.published, f.service, f.definition
	beforeTasks := len(store.OutboxRows())
	updated, err := registry.Update(ctx, appreference.UpdateCommand{
		Dictionary: "color",
		ID:         legacy.Entry.ID,
		IfMatch:    legacy.Entry.Revision,
		Metadata:   json.RawMessage(`{"baseColors":["Зелёный"]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	frozen, _ := service.Current(ctx)
	tasks := store.OutboxRows()
	var event appreference.Event
	if !reflect.DeepEqual(published, frozen) || len(tasks) != beforeTasks+1 ||
		tasks[beforeTasks].Kind != appreference.TaskChanged ||
		json.Unmarshal(tasks[beforeTasks].Payload, &event) != nil || event.RevisionTo != updated.Revision ||
		event.RevisionFrom != legacy.Entry.Revision || len(event.Kinds) != 0 {
		t.Fatal("правка метаданных должна объявить новую ревизию без перепубликации таксономии")
	}
	if _, err := service.LoadPart(ctx, "schemas", definition, frozen.Version); err != nil {
		t.Fatal(err)
	}
	for {
		job, err := service.RevalidateNext(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if job == nil {
			break
		}
	}
	product, _ := store.Product("t1", "p5")
	if !reflect.DeepEqual(product.Card.Publication.AttributeFacetValues["color"], []string{"Зелёный"}) {
		t.Fatal("публикация не перепроверила товар")
	}
}
