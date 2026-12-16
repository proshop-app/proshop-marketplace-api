package catalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	apppromotion "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	httppromotion "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/testutil/catalogfixture"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type cacheTestIndex struct {
	*fake.Index
	err error
}

func (i *cacheTestIndex) Search(ctx context.Context, query ports.OfferQuery) (ports.OfferPage, error) {
	if i.err != nil {
		return ports.OfferPage{}, i.err
	}
	return i.Index.Search(ctx, query)
}

func (i *cacheTestIndex) Get(ctx context.Context, id string) (ports.OfferDocument, bool, error) {
	if i.err != nil {
		return ports.OfferDocument{}, false, i.err
	}
	return i.Index.Get(ctx, id)
}

func (i *cacheTestIndex) GetMany(ctx context.Context, keys []ids.OfferID) ([]ports.OfferDocument, error) {
	if i.err != nil {
		return nil, i.err
	}
	return i.Index.GetMany(ctx, keys)
}

func (i *cacheTestIndex) Group(ctx context.Context, tenant, group string) (ports.OfferGroup, error) {
	if i.err != nil {
		return ports.OfferGroup{}, i.err
	}
	return i.Index.Group(ctx, tenant, group)
}

func TestCatalogPublicCacheOnlyOnSuccess(t *testing.T) {
	store := fake.NewStore()
	// Рекламный подбор обращается к поиску только при оплаченном размещении.
	store.SeedPromotion(promotion.CampaignState{
		ID:            "00000000-0000-0000-0000-000000000001",
		Status:        promotion.Active,
		PlacementCode: promotion.SearchSlot,
		Period:        promotion.Period{From: "0001-01-01", To: "0001-01-07"},
	})
	index := &cacheTestIndex{Index: fake.NewIndex()}
	if err := index.Put(context.Background(), []ports.OfferDocument{
		{
			ID:        "t1~p1",
			TenantID:  "t1",
			ProductID: "p1",
			Visible:   true,
		},
	}); err != nil {
		t.Fatal(err)
	}
	clock := fake.NewClock(time.Time{})
	queries := catalogfixture.NewCatalogQueries(store, index, nil, nil, nil, clock)
	catalog := Handlers{queries: queries}
	service := apppromotion.NewService(store, clock, nil, index, apppromotion.Config{
		Catalog:  queries,
		Location: time.UTC,
		Random:   fake.Random{},
	})
	sponsored := httppromotion.New(httppromotion.Dependencies{
		Service:      service,
		Presentation: queries,
	})
	for _, route := range []struct {
		name    string
		path    string
		invalid string
		handler http.HandlerFunc
	}{
		{"list", "/?q=item", "/?limit=invalid", catalog.List},
		{"card", "/", "/", catalog.Card},
		{"variants", "/", "/", catalog.variants},
		{"sponsored", "/?q=item", "/?limit=invalid", sponsored.Sponsored},
		{"listIDs", "/?ids=t1~p1", "/?ids=invalid", catalog.List},
	} {
		t.Run(route.name, func(t *testing.T) {
			for _, status := range []int{200, 400, 404, 503} {
				t.Run(strconv.Itoa(status), func(t *testing.T) {
					index.err = nil
					path := route.path
					if status == 400 {
						path = route.invalid
					}
					if status == 404 {
						index.err = errs.New(errs.NotFound, "catalog.offer_not_found", "не найдено")
					}
					if status == 503 {
						index.err = errs.New(errs.Unavailable, "catalog.unavailable", "каталог недоступен")
					}
					request := httptest.NewRequest(http.MethodGet, path, nil)
					request.SetPathValue("offerId", "t1~p1")
					request.SetPathValue("tenantId", "t1")
					request.SetPathValue("groupId", "group")
					if status == 400 {
						request.SetPathValue("offerId", "invalid")
						request.SetPathValue("tenantId", "")
					}
					response := httptest.NewRecorder()
					route.handler(response, request)
					want := status
					// Пакетное чтение переводит любой отказ индекса в 503.
					if route.name == "listIDs" && status == 404 {
						want = 503
					}
					assertCatalogCache(t, response, want)
				})
			}
		})
	}
}

func assertCatalogCache(t *testing.T, response *httptest.ResponseRecorder, status int) {
	t.Helper()
	cache := response.Result().Header.Get("Cache-Control")
	if response.Code != status || strings.Contains(cache, "public") != (status == http.StatusOK) {
		t.Fatal(response.Code, cache, response.Body.String())
	}
	if status == http.StatusOK && cache != "public, max-age=30" {
		t.Fatal(cache)
	}
}
