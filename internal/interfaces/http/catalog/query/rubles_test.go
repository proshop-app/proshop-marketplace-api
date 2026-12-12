package query

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPublicRublesQueriesKeepKopecksInside(t *testing.T) {
	query, err := ParseOfferQuery(httptest.NewRequest(http.MethodGet, "/?priceMin=123.45&priceMax=500", nil))
	if err != nil || query.PriceMin == nil || *query.PriceMin != 12345 ||
		query.PriceMax == nil || *query.PriceMax != 50000 {
		t.Fatalf("границы не переведены в копейки: %+v, %v", query, err)
	}
	for _, value := range []string{"123.456", "1e2", "10000000000000", "NaN"} {
		_, err := ParseOfferQuery(httptest.NewRequest(http.MethodGet, "/?priceMin="+value, nil))
		if err == nil {
			t.Fatalf("принята граница %q", value)
		}
	}
}
