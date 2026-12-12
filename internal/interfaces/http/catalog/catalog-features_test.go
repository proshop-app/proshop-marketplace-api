package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	catalogview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog/view"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/internal/testutil/catalogfixture"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func TestCatalogFeaturesHTTP(t *testing.T) {
	store, index, platform := fake.NewStore(), fake.NewIndex(), fake.NewPlatform()
	features := &fake.CatalogFeatures{}
	store.SeedTaxonomy(taxonomy.Definition{})
	q := catalogfixture.NewCatalogQueries(store, index, platform, features, features, fake.NewClock(time.Time{}))
	h := Handlers{queries: q}
	platform.Reviews = []ports.Review{{Author: "Имя", Rating: 5, CreatedAt: time.Now()}}
	if err := index.Put(context.Background(), []ports.OfferDocument{
		{
			ID:        "t1~p1",
			Visible:   true,
			Listed:    true,
			Version:   1,
			Rating:    &catalog.Rating{Value: 4.5, Count: 2},
			Price:     money.FromKopecks(100).Kopecks(),
			BasePrice: money.FromKopecks(100).Kopecks(),
		},
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path    string
		handler http.HandlerFunc
		status  int
	}{
		{"/reviews?limit=1&offset=0", h.Reviews, 200},
		{"/reviews?limit=101", h.Reviews, 400},
		{"/reviews?offset=-1", h.Reviews, 400},
		{"/reviews?limit=bad", h.Reviews, 400},
		{"/recommendations?context=home&deliveryRegion=RU-MOW", h.Recommendations, 200},
		{"/recommendations?context=bad", h.Recommendations, 400},
		{"/recommendations?context=offer", h.Recommendations, 400},
		{"/offers?sort=rating", h.List, 200},
	} {
		t.Run(tc.path, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, tc.path, nil)
			r.Header.Set("X-Marketplace-Money-Unit", "RUB")
			r.SetPathValue("offerId", "t1~p1")
			w := httptest.NewRecorder()
			tc.handler(w, r)
			if w.Code != tc.status {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/reviews", nil)
	r.Header.Set("X-Marketplace-Money-Unit", "RUB")
	r.SetPathValue("offerId", "t1~p1")
	h.Reviews(w, r)
	if w.Header().Get("Cache-Control") != "public, max-age=30" {
		t.Fatal(w.Header())
	}
	var page ports.ReviewPage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || page.Total != 1 {
		t.Fatal(page, err)
	}
	index.Facets = []ports.Facet{
		{
			Code:    "price",
			Type:    "number",
			Count:   1,
			Buckets: []ports.PriceBucket{{From: 0, To: 1000, Count: 1}},
		},
	}
	list := httptest.NewRecorder()
	h.List(list, httptest.NewRequest(http.MethodGet, "/offers?sort=rating", nil))
	var offers OfferPageJSON
	if err := json.Unmarshal(list.Body.Bytes(), &offers); err != nil || len(offers.Items) != 1 {
		t.Fatal(list.Body.String(), err)
	}
	if !strings.Contains(list.Body.String(), `"buckets":[{"from":0.00,"to":10.00,"count":1}]`) {
		t.Fatal(list.Body.String())
	}
	rating := offers.Items[0].Rating
	if rating == nil || rating.Value != 4.5 || rating.Count != 2 {
		t.Fatal(rating)
	}
}

func TestOfferWithoutRating(t *testing.T) {
	item := catalogview.Offer(ports.OfferDocument{}, &appcatalog.TaxonomyPresentation{})
	if item.Rating != nil {
		t.Fatal(item)
	}
}

func TestRecommendationsPrivateResponse(t *testing.T) {
	store, index, platform := fake.NewStore(), fake.NewIndex(), fake.NewPlatform()
	features := &fake.CatalogFeatures{}
	queries := catalogfixture.NewCatalogQueries(store, index, platform, features, features, fake.NewClock(time.Time{}))
	h := Handlers{queries: queries}
	for _, buyer := range []ids.UUID{"", "buyer"} {
		request := httptest.NewRequest(http.MethodGet, "/recommendations?context=home", nil)
		request.Header.Set("X-Marketplace-Money-Unit", "RUB")
		request = httpkit.WithBuyer(request, buyer)
		response := httptest.NewRecorder()
		h.Recommendations(response, request)
		if response.Code != 200 || response.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal(response.Code, response.Header(), response.Body.String())
		}
		var body recommendationsJSON
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil ||
			body.Items == nil || body.Reason != "popular" {
			t.Fatal(body, err)
		}
	}
}

func TestReviewsHiddenAndUnavailable(t *testing.T) {
	store, index, platform := fake.NewStore(), fake.NewIndex(), fake.NewPlatform()
	h := Handlers{queries: catalogfixture.NewCatalogQueries(
		store,
		index,
		platform,
		nil,
		nil,
		fake.NewClock(time.Time{}),
	)}
	request := httptest.NewRequest(http.MethodGet, "/reviews", nil)
	request.Header.Set("X-Marketplace-Money-Unit", "RUB")
	request.SetPathValue("offerId", "t1~p1")
	hidden := ports.OfferDocument{ID: "t1~p1", Visible: false, Version: 1}
	if err := index.Put(context.Background(), []ports.OfferDocument{hidden}); err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	h.Reviews(response, request)
	if response.Code != 404 {
		t.Fatal(response.Code, response.Body.String())
	}
	visible := ports.OfferDocument{ID: "t1~p1", Visible: true, Version: 2}
	if err := index.Put(context.Background(), []ports.OfferDocument{visible}); err != nil {
		t.Fatal(err)
	}
	platform.ReviewsErr = errs.New(errs.Unavailable, "platform.reviews_unavailable", "отзывы недоступны")
	response = httptest.NewRecorder()
	h.Reviews(response, request)
	if response.Code != 503 {
		t.Fatal(response.Code, response.Body.String())
	}
}

func TestRecommendationsViewedValidation(t *testing.T) {
	features := &fake.CatalogFeatures{}
	q := catalogfixture.NewCatalogQueries(
		fake.NewStore(),
		fake.NewIndex(),
		fake.NewPlatform(),
		features,
		features,
		fake.NewClock(time.Time{}),
	)
	h := Handlers{queries: q}
	for _, query := range []string{"&viewed=bad", "&viewed=", strings.Repeat("&viewed=t1~p1", 21)} {
		r := httptest.NewRequest(http.MethodGet, "/recommendations?context=home"+query, nil)
		w := httptest.NewRecorder()
		h.Recommendations(w, r)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "catalog.invalid_query") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if features.Calls != 0 || features.ViewedCalls != 0 {
		t.Fatal("невалидный запрос дошёл до проекции")
	}
	r := httptest.NewRequest(http.MethodGet, "/recommendations?context=home"+strings.Repeat("&viewed=t1~p1", 20), nil)
	w := httptest.NewRecorder()
	h.Recommendations(w, r)
	if w.Code != http.StatusOK || features.ViewedCalls != 1 || len(features.Viewed) != 1 {
		t.Fatal(w.Code, w.Body.String(), features)
	}
}
