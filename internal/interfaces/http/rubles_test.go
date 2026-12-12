package http

import (
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	appcart "github.com/proshop-app/proshop-marketplace/internal/application/cart"
	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	httpcart "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/cart"
	checkoutview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout/view"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func TestMoneyContractRejectsOldClientsBeforeMutation(t *testing.T) {
	for _, header := range []string{"", "KOPECKS", "rub", "RUB, RUB"} {
		called := false
		next := func(w http.ResponseWriter, _ *http.Request) {
			called = true
			w.WriteHeader(http.StatusCreated)
		}
		handler := httpkit.MoneyContract("/api/v1/cart/lines", httpkit.RublesRequired, next)
		request := httptest.NewRequest(http.MethodPost, "/api/v1/cart/lines", strings.NewReader(`{"quantity":2}`))
		if header != "" {
			request.Header.Set(httpkit.MoneyUnitHeader, header)
		}
		response := httptest.NewRecorder()
		handler(response, request)
		if called || response.Code != http.StatusConflict ||
			!strings.Contains(response.Body.String(), `"code":"api.money_unit_required"`) ||
			response.Header().Get(httpkit.MoneyUnitHeader) != "RUB" {
			t.Fatalf("старый клиент не остановлен: %q %d %s", header, response.Code, response.Body.String())
		}
	}
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/catalog/offers"},
		{http.MethodPost, "/api/v1/cart/lines"},
		{http.MethodPut, "/api/v1/operator/promotion/placements/x"},
	} {
		response := httptest.NewRecorder()
		handler := NewHandler(Deps{
			Budget: httpkit.Budget{
				RequestTimeout:         time.Minute,
				ReferenceImportTimeout: time.Minute,
			},
			Registerer: prometheus.NewRegistry(),
			Logger:     slog.Default(),
		})
		handler.ServeHTTP(response, httptest.NewRequest(tc.method, tc.path, nil))
		if response.Code != http.StatusConflict {
			t.Fatalf("защита не подключена к маршрутам: %s %d", tc.path, response.Code)
		}
	}

	for _, tc := range []struct {
		path   string
		marker string
	}{
		{"/api/v1/cart", "RUB"},
		{"/api/v1/taxonomy/categories", "RUB"},
		{"/api/v1/internal/tenants/t1/promotion/campaigns", ""},
		{"/health", ""},
	} {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, tc.path, nil)
		request.Header.Set(httpkit.MoneyUnitHeader, "RUB")
		httpkit.MoneyContract(tc.path, 0, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})(response, request)
		if response.Code != http.StatusNoContent || response.Header().Get(httpkit.MoneyUnitHeader) != tc.marker {
			t.Fatalf("маркер %s: %d %v", tc.path, response.Code, response.Header())
		}
	}
}

func TestCartAndCheckoutServerBreakdown(t *testing.T) {
	line := cart.Line{
		Offer:     ids.OfferID{Tenant: "t1", Product: "p1"},
		Quantity:  3,
		Price:     money.FromKopecks(12345),
		Discounts: []cart.Discount{{Amount: money.FromKopecks(1234)}},
	}
	state := cart.State{Lines: []cart.Line{line}}
	view, err := appcart.Snapshot(state)
	body := httpcart.Response(view)
	if err != nil || body.Total != 35801 || body.BaseTotal != 37035 || body.Discount != 1234 ||
		body.Lines[0].DiscountPercent != 3 || body.Groups[0].Total != 35801 || body.Groups[0].Discount != 1234 {
		t.Fatalf("корзина: %+v, %v", body, err)
	}
	raw, err := json.Marshal(body)
	if err != nil || !strings.Contains(string(raw), `"total":358.01`) ||
		!strings.Contains(string(raw), `"baseAmount":370.35`) || !strings.Contains(string(raw), `"discount":12.34`) {
		t.Fatalf("не рубли в ответе: %s, %v", raw, err)
	}
	if state.Lines[0].Price.Kopecks() != 12345 || state.Lines[0].Discounts[0].Amount.Kopecks() != 1234 {
		t.Fatal("транспорт изменил доменный снимок")
	}
	checkoutState := checkout.State{
		GoodsTotal:    money.FromKopecks(35801),
		DeliveryTotal: money.FromKopecks(123),
		Total:         money.FromKopecks(35924),
		Groups: []checkout.Group{{
			TenantID:      "t1",
			Status:        checkout.GroupPaid,
			Goods:         money.FromKopecks(35801),
			DeliveryPrice: money.FromKopecks(123),
			Lines:         []checkout.Line{{Price: line.Price, Quantity: 3, Discounts: line.Discounts}},
			CurrentPrices: []checkout.PriceChange{{ProductID: "p1", Price: money.FromKopecks(12346)}},
		}},
	}
	purchase, err := toCheckoutJSON(checkoutState)
	if err != nil || purchase.BaseTotal != 37035 || purchase.Discount != 1234 ||
		purchase.Groups[0].Total != 35924 || purchase.PaidTotal != 35924 {
		t.Fatalf("оформление: %+v, %v", purchase, err)
	}
	raw, err = json.Marshal(purchase)
	if err != nil || !strings.Contains(string(raw), `"currentPrices":[{"productId":"p1","price":123.46}]`) {
		t.Fatalf("изменения цены: %s, %v", raw, err)
	}
	_, _, percent, err := cart.PriceBreakdown(money.FromKopecks(200), 1, money.FromKopecks(199))
	if err != nil || percent != 1 {
		t.Fatalf("округление 0.5%%: %d, %v", percent, err)
	}
	overflow := cart.State{Lines: []cart.Line{{Price: money.FromKopecks(math.MaxInt64), Quantity: 2}}}
	if _, err := appcart.Snapshot(overflow); err == nil {
		t.Fatal("не поймано переполнение количества")
	}
}

func TestOpenAPIMoneyGuardMatchesServedRoutes(t *testing.T) {
	doc, _ := loadSpec(t)
	for _, route := range routes(Deps{
		Budget: httpkit.Budget{
			RequestTimeout:         time.Minute,
			ReferenceImportTimeout: time.Minute,
		},
	}) {
		if route.Method == "" {
			continue
		}
		operation := doc.Paths[route.Path][strings.ToLower(route.Method)].(map[string]any)
		hasGuard := false
		parameters, _ := operation["parameters"].([]any)
		for _, raw := range parameters {
			parameter := raw.(map[string]any)
			if parameter["$ref"] == "#/components/parameters/MoneyUnit" {
				hasGuard = true
			}
		}
		wantGuard := route.Money.Required(route.Method)
		if hasGuard != wantGuard {
			t.Errorf("денежный заголовок OpenAPI %s %s: %v вместо %v", route.Method, route.Path, hasGuard, wantGuard)
		}
		if wantGuard {
			responses := operation["responses"].(map[string]any)
			if _, documented := responses["409"]; !documented {
				t.Errorf("не описан 409 денежного контракта: %s %s", route.Method, route.Path)
			}
		}
	}
}

func toCheckoutJSON(state checkout.State) (checkoutview.CheckoutJSON, error) {
	view, err := appcheckout.Snapshot(state)
	if err != nil {
		return checkoutview.CheckoutJSON{}, err
	}
	return checkoutview.Checkout(view), nil
}
