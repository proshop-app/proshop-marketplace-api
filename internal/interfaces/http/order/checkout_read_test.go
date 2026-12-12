package order

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	checkoutview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout/view"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

type checkoutReadResponse struct {
	Items  []json.RawMessage       `json:"items"`
	Issues []appcheckout.ReadIssue `json:"issues"`
	Next   string                  `json:"next"`
	Error  httpkit.ErrorDetail     `json:"error"`
}

func TestCheckoutListSkipsInvalidSnapshotHTTP(t *testing.T) {
	store := fake.NewStore()
	service := appcheckout.NewService(store, nil, nil, nil, nil, nil, appcheckout.Config{})
	items := []checkout.State{
		{ID: "healthy-before"},
		{
			ID:         "invalid-totals",
			GoodsTotal: money.FromKopecks(1),
			Groups:     []checkout.Group{{TenantID: "t1"}},
		},
		{ID: "healthy-after"},
		{
			ID:        "invalid-date",
			CreatedAt: time.Date(10000, time.January, 1, 0, 0, 0, 0, time.UTC),
		},
	}
	page := appcheckout.ListPage[checkout.State]{
		Items: items,
		Next:  checkout.ListCursor{ID: items[3].ID},
	}
	for _, operator := range []bool{true, false} {
		if !operator {
			page.Issues = []appcheckout.ReadIssue{{CheckoutID: "skipped", Reason: checkout.ReadGroup}}
		}
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		recorder := httptest.NewRecorder()
		view, err := service.OrderListSnapshot(request.Context(), page, operator, EncodeCheckout)
		WriteOrderList(recorder, request, view, err)
		var body checkoutReadResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if recorder.Code != http.StatusOK || len(body.Items) != 2 || body.Next != string(page.Next.ID) {
			t.Fatalf("ошибка преобразования снимка прервала страницу: %s", recorder.Body.String())
		}
		for i, expected := range []checkout.State{items[0], items[2]} {
			var item checkoutview.CheckoutJSON
			if err := json.Unmarshal(body.Items[i], &item); err != nil || item.ID != string(expected.ID) {
				t.Fatalf("покупка %d: %s, %v", i, body.Items[i], err)
			}
		}
		if operator && (len(body.Issues) != 2 || body.Issues[0].CheckoutID != items[1].ID ||
			body.Issues[1].CheckoutID != items[3].ID) {
			t.Fatalf("оператор не увидел ошибку: %s", recorder.Body.String())
		}
		if !operator && strings.Contains(recorder.Body.String(), `"issues"`) {
			t.Fatalf("покупатель увидел диагностику: %s", recorder.Body.String())
		}
	}
}
