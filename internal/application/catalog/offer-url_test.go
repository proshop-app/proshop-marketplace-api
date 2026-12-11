package catalog_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type offerURLHistory struct {
	calls *[]string
}

func (h offerURLHistory) ByURL(_ context.Context, slug, url string) (ids.OfferID, error) {
	*h.calls = append(*h.calls, "history:"+slug+"/"+url)
	if slug == "t1" && url == "old" {
		return ids.OfferID{Tenant: "t1", Product: "p1"}, nil
	}
	return ids.OfferID{}, catalog.ErrOfferNotFound
}

func TestOfferByURLReadCounts(t *testing.T) {
	ctx := context.Background()
	index := fake.NewIndex()
	if err := index.Put(ctx, []ports.OfferDocument{
		{
			ID:         "t1~p1",
			SellerSlug: "t1",
			URL:        "current",
			Visible:    true,
		},
		{
			ID:         "t1~p2",
			SellerSlug: "t1",
			URL:        "hidden",
		},
	}); err != nil {
		t.Fatal(err)
	}

	var calls []string
	index.BeforeGetByURL = func(_ context.Context, slug, url string) error {
		calls = append(calls, "search:"+slug+"/"+url)
		return nil
	}
	index.BeforeGet = func(_ context.Context, id string) error {
		calls = append(calls, "search:"+id)
		return nil
	}
	queries := appcatalog.NewQueries(nil, index, nil, nil, nil, nil, offerURLHistory{calls: &calls})
	for _, tc := range []struct {
		url   string
		calls []string
		id    string
	}{
		{
			url:   "CURRENT",
			calls: []string{"search:t1/current"},
			id:    "t1~p1",
		},
		{
			url:   "OLD",
			calls: []string{"search:t1/old", "history:t1/old", "search:t1~p1"},
			id:    "t1~p1",
		},
		{
			url:   "missing",
			calls: []string{"search:t1/missing", "history:t1/missing"},
		},
		{
			url:   "hidden",
			calls: []string{"search:t1/hidden"},
		},
	} {
		t.Run(tc.url, func(t *testing.T) {
			calls = nil
			got, err := queries.OfferByURL(ctx, "t1", tc.url)
			if tc.id == "" && !errors.Is(err, catalog.ErrOfferNotFound) ||
				tc.id != "" && (err != nil || got.ID != tc.id || got.URL != "current") {
				t.Fatalf("карточка %q / %q: %v", got.ID, got.URL, err)
			}
			if !slices.Equal(calls, tc.calls) {
				t.Fatalf("запросы: %v, ожидалось %v", calls, tc.calls)
			}
		})
	}
}
