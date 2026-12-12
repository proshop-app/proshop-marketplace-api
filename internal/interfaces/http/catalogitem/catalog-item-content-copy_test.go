package catalogitem_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	transport "github.com/proshop-app/proshop-marketplace/internal/interfaces/http"
	httpcatalogitem "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalogitem"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/variantref"
)

const (
	copyPath        = "/api/v1/internal/tenants/shop-b/catalog-items/42/authorize-images"
	copyServerToken = "fixture-server-token"
	copySearchToken = "fixture-search-token"
	copyImage       = "https://cdn.example/variant.webp"
)

type routeVariantSource struct {
	calls int
}

func (s *routeVariantSource) CopyableVariants(
	_ context.Context, _ ids.TenantID, _ int64, keys []catalogitem.VariantSourceKey,
) (map[int]catalogitem.VariantSourceContent, error) {
	s.calls++
	result := make(map[int]catalogitem.VariantSourceContent, len(keys))
	for _, key := range keys {
		result[key.Position] = catalogitem.VariantSourceContent{Images: []string{copyImage}}
	}
	return result, nil
}

func TestAuthorizeImagesRoutesVariantBatch(t *testing.T) {
	source := &routeVariantSource{}
	service := catalogitem.NewContentCopy(nil)
	service.SetVariantSources(source, copySearchToken)
	handler := transport.NewHandler(transport.Deps{
		Budget: httpkit.Budget{
			RequestTimeout:         time.Minute,
			ReferenceImportTimeout: time.Minute,
		},
		Registerer:     prometheus.NewRegistry(),
		Logger:         slog.Default(),
		ServerAPIToken: copyServerToken,
		CatalogItem: httpcatalogitem.Dependencies{
			ContentCopy: service,
		},
	})
	ref, err := variantref.New(copySearchToken).Seal("shop-b", "42", variantref.Source{
		ID:    "c2hvcC1h.cDE",
		Tuple: `[{"code":"size","kind":"dictionary","value":"market-size-id"}]`,
		Scope: variantref.Scope([]variantref.Axis{{
			Code:       "size",
			Type:       "dictionary",
			Dictionary: "sizes",
		}}),
		Version:         1,
		TaxonomyVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	call := func(token string, rows string, status int) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, copyPath, strings.NewReader(rows))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("HTTP %d вместо %d: %s", rec.Code, status, rec.Body.String())
		}
		return rec.Body.String()
	}
	row := `{"rowKey":"row-1","sourceRef":"` + ref + `","images":["` + copyImage + `"]}`
	batch := `{"rows":[` + row + `]}`
	call("wrong", batch, http.StatusUnauthorized)
	call(copyServerToken, `{"rows":[`+row+`],"images":["`+copyImage+`"]}`, http.StatusBadRequest)
	assertCopyResult(t, call(copyServerToken, batch, http.StatusOK), catalogitem.VariantCopyResult{
		Allowed: true,
		Errors:  []catalogitem.VariantCopyFailure{},
	})
	wrong := `{"rowKey":"row-2","sourceRef":"` + ref + `","description":"Чужой текст"}`
	denied := call(copyServerToken, `{"rows":[`+row+`,`+wrong+`]}`, http.StatusOK)
	assertCopyResult(t, denied, catalogitem.VariantCopyResult{
		Errors: []catalogitem.VariantCopyFailure{{
			RowKey: "row-2",
			Code:   "catalog.variant_content_denied",
		}},
	})
	if source.calls != 2 {
		t.Fatalf("ожидалось одно чтение на пакет: %d", source.calls)
	}
}

func assertCopyResult(t *testing.T, body string, want catalogitem.VariantCopyResult) {
	t.Helper()
	var result catalogitem.VariantCopyResult
	if err := json.Unmarshal([]byte(body), &result); err != nil || !reflect.DeepEqual(result, want) {
		t.Fatalf("ответ %s вместо %+v: %v", body, want, err)
	}
}
