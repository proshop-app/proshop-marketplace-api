package http_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	app "github.com/proshop-app/proshop-marketplace/internal/application/participant"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	transport "github.com/proshop-app/proshop-marketplace/internal/interfaces/http"
	httpbuyer "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	httpoperator "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/operator"
	httpparticipant "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func TestStoreCardHTTP(t *testing.T) {
	store := fake.NewStore()
	logo, cover := "logo-key", "cover-key"
	state := participant.State{
		TenantID: "t1",
		Slug:     "shop",
		Name:     "Магазин",
		Stage:    participant.StageConnected,
		Version:  1,
		Delivery: participant.DeliverySettings{Regions: []string{"RU-AD"}, Carriers: []string{"cdek", "yandex"}},

		StoreCard: participant.StoreCard{
			Readiness: participant.CardReadiness{Ready: true},
			Profile:   participant.Profile{Logo: &logo, Cover: &cover},
		},
	}
	store.SeedParticipant(state)
	store.SeedTenant(participant.TenantState{
		TenantID: "t1",
		Slug:     "shop",
		Status:   participant.TenantActive,
		Version:  1,
	})
	store.SeedProduct(catalog.ProductState{
		TenantID:  "t1",
		ProductID: "p1",
		Card:      catalog.Card{Name: "Товар", Visible: true, Publication: taxonomy.Publication{Published: true}},
		HasPrice:  true,
		Price:     money.FromKopecks(19999),
		BasePrice: money.FromKopecks(19999),
	})
	store.SeedVerdict(moderation.VerdictState{TenantID: "t1", ProductID: "p1", Status: moderation.Allowed})
	service := app.NewService(store, fake.NewClock(t0), &fake.IDs{})
	refresh := func() {
		t.Helper()
		task := ports.Task{Kind: ports.TaskStoreCard, TenantID: "t1"}
		if err := service.RefreshStoreCard(context.Background(), task); err != nil {
			t.Fatal(err)
		}
	}
	refresh()
	handler := transport.NewHandler(transport.Deps{
		Budget: httpkit.Budget{
			RequestTimeout:         time.Minute,
			ReferenceImportTimeout: time.Minute,
		},
		Buyer: httpbuyer.Dependencies{
			Features: appbuyer.NewFeatures(
				store,
				nil,
				&fake.PickupLookup{},
			),
		},
		Participant: httpparticipant.Dependencies{
			BuyerFeatures: appbuyer.NewFeatures(
				store,
				nil,
				&fake.PickupLookup{},
			),
			Service: service,
		},
		Registerer:     prometheus.NewRegistry(),
		Logger:         slog.Default(),
		ServerAPIToken: "server-token",
		Operator: httpoperator.Dependencies{
			Token: token,
		},
	})
	call := func(method, path, body, bearer string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-Marketplace-Money-Unit", "RUB")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, response.Code, response.Body.String())
		}
		return response
	}
	const directory = "/api/v1/shops/directory/snapshot"
	first := call(http.MethodGet, directory, "", "", http.StatusOK)
	var snapshot ports.ShopDirectory
	if err := json.Unmarshal(first.Body.Bytes(), &snapshot); err != nil ||
		len(snapshot.Items) != 1 || snapshot.Items[0].Slug != "shop" || snapshot.Items[0].SizeTier != 1 ||
		!strings.Contains(first.Body.String(), `"sizeTier":1`) ||
		strings.Contains(first.Body.String(), `"offers"`) || strings.Contains(first.Body.String(), `"fromPrice"`) {
		t.Fatal(first.Header(), first.Body.String(), err)
	}
	since := directory + "?since=" + strconv.FormatInt(snapshot.Revision, 10)
	unchanged := call(http.MethodGet, since, "", "", http.StatusNotModified)
	if unchanged.Body.Len() != 0 || unchanged.Header().Get("ETag") != first.Header().Get("ETag") {
		t.Fatal(unchanged.Code, unchanged.Header(), unchanged.Body.String())
	}
	call(http.MethodGet, directory+"?since=-1", "", "", http.StatusBadRequest)
	sync := "/api/v1/internal/tenants/t1/settings/sync"
	summary := "/api/v1/internal/tenants/t1/store-card"
	for _, bearer := range []string{"", token, "wrong"} {
		call("POST", sync, "", bearer, http.StatusUnauthorized)
		call("GET", summary, "", bearer, http.StatusUnauthorized)
	}
	call("POST", sync, "", "server-token", http.StatusAccepted)
	call("POST", sync, "", "server-token", http.StatusAccepted)
	if rows := store.OutboxRows(); len(rows) != 1 || rows[0].Kind != app.TaskSyncSettings {
		t.Fatal(rows)
	}
	responseSummary := call("GET", summary, "", "server-token", http.StatusOK)
	var summaryBody map[string]json.RawMessage
	if err := json.Unmarshal(responseSummary.Body.Bytes(), &summaryBody); err != nil {
		t.Fatal(err)
	}
	if string(summaryBody["fromPrice"]) != "19999" {
		t.Fatal("служебная сводка должна сохранять копейки", string(summaryBody["fromPrice"]))
	}
	keys := []string{}
	for key := range summaryBody {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	summaryKeys := "badge categories fromPrice hidden offers products rank rating uncategorized"
	wantKeys := strings.Fields(summaryKeys)
	if !reflect.DeepEqual(keys, wantKeys) {
		t.Fatal(keys)
	}
	// Имя задаёт магазин в сверке: ручки переименования участника нет.
	call("PATCH", "/api/v1/operator/participants/t1", `{"name":"Другое имя"}`, token, http.StatusNotFound)
	hide := "/api/v1/operator/participants/t1/card/hide"
	call("POST", hide, `{"key":"name","reason":"Причина"}`, token, http.StatusBadRequest)
	call("DELETE", hide+"/name", "", token, http.StatusBadRequest)
	hiddenResponse := call("POST", hide, `{"key":"logo","reason":"Причина"}`, token, http.StatusOK)
	var member struct {
		Card struct {
			Logo   *string                  `json:"logo"`
			Cover  *string                  `json:"cover"`
			Hidden []participant.CardHidden `json:"hidden"`
		} `json:"card"`
	}
	if err := json.Unmarshal(hiddenResponse.Body.Bytes(), &member); err != nil {
		t.Fatal(err)
	}
	if member.Card.Logo == nil || *member.Card.Logo != logo {
		t.Fatal(member)
	}
	if len(member.Card.Hidden) != 1 || member.Card.Hidden[0].Reason != "Причина" {
		t.Fatal(member)
	}
	const shopPath = "/api/v1/shops/shop"
	response := call("GET", shopPath, "", "", http.StatusOK)
	if !strings.Contains(response.Body.String(), `"cover":"cover-key"`) {
		t.Fatal(response.Body.String())
	}
	hiddenResponse = call("POST", hide, `{"key":"cover","reason":"Обложка"}`, token, http.StatusOK)
	if err := json.Unmarshal(hiddenResponse.Body.Bytes(), &member); err != nil {
		t.Fatal(err)
	}
	if member.Card.Cover == nil || *member.Card.Cover != cover || len(member.Card.Hidden) != 2 ||
		member.Card.Hidden[1].Key != "cover" || member.Card.Hidden[1].Reason != "Обложка" {
		t.Fatal(member)
	}
	response = call("GET", shopPath, "", "", http.StatusOK)
	if !strings.Contains(response.Body.String(), `"cover":null`) {
		t.Fatal(response.Body.String())
	}
	refresh()
	for _, path := range []string{"/api/v1/shops", "/api/v1/shops/shop"} {
		response := call("GET", path, "", "", http.StatusOK)
		body := response.Body.String()
		if !strings.Contains(body, `"logo":null`) || strings.Contains(body, `"showcase":`) ||
			strings.Contains(body, `"initial":`) ||
			strings.Contains(body, `"appearance":`) {
			t.Fatal(body)
		}
		if response.Header().Get("X-Marketplace-Money-Unit") != "RUB" {
			t.Fatal(response.Header())
		}
		if path == "/api/v1/shops" {
			if strings.Contains(body, `"cover":`) {
				t.Fatal(body)
			}
			var page struct {
				Items []struct {
					FromPrice json.Number             `json:"fromPrice"`
					Color     json.RawMessage         `json:"color"`
					Products  []ports.ShopCardProduct `json:"products"`
				} `json:"items"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
				t.Fatal(err)
			}
			if len(page.Items) != 1 || page.Items[0].FromPrice.String() != "199.99" || page.Items[0].Color != nil {
				t.Fatal("публичная карточка должна возвращать дробные рубли", page)
			}
		}
		if path == "/api/v1/shops" && !strings.Contains(body, `"products":[{"productId":`) {
			t.Fatal("публичная карточка не содержит фактический товар", body)
		}
		if response.Header().Get("Cache-Control") != "public, max-age=0, must-revalidate" {
			t.Fatal(response.Header())
		}
		cached := httptest.NewRequest(http.MethodGet, path, nil)
		cached.Header.Set("X-Marketplace-Money-Unit", "RUB")
		cached.Header.Set("If-None-Match", response.Header().Get("ETag"))
		cachedResponse := httptest.NewRecorder()
		handler.ServeHTTP(cachedResponse, cached)
		if cachedResponse.Code != http.StatusNotModified {
			t.Fatal(cachedResponse.Code)
		}

	}
	shown := call("DELETE", hide+"/cover", "", token, http.StatusOK)
	if err := json.Unmarshal(shown.Body.Bytes(), &member); err != nil {
		t.Fatal(err)
	}
	if member.Card.Cover == nil || *member.Card.Cover != cover || len(member.Card.Hidden) != 1 ||
		member.Card.Hidden[0].Key != "logo" {
		t.Fatal(member)
	}
	call("DELETE", hide+"/logo", "", token, http.StatusOK)
	refresh()
	response = call("GET", shopPath, "", "", http.StatusOK)
	if !strings.Contains(response.Body.String(), `"logo":"logo-key"`) ||
		!strings.Contains(response.Body.String(), `"cover":"cover-key"`) {
		t.Fatal(response.Body.String())
	}
	var header map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &header); err != nil {
		t.Fatal(err)
	}
	keys = keys[:0]
	for key := range header {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	headerKeys := "categories cover isNew logo name offers rating slug subscribers tenantId"
	wantKeys = strings.Fields(headerKeys)
	if !reflect.DeepEqual(keys, wantKeys) {
		t.Fatal(keys)
	}
	state, _ = store.Participant("t1")
	state.StoreCard.Readiness.Ready = false
	store.SeedParticipant(state)
	refresh()
	response = call("GET", "/api/v1/shops", "", "", http.StatusOK)
	if !strings.Contains(response.Body.String(), `"items":[]`) {
		t.Fatal(response.Body.String())
	}
	response = call("GET", "/api/v1/shops/shop", "", "", http.StatusOK)
	if !strings.Contains(response.Body.String(), `"logo":"logo-key"`) {
		t.Fatal(response.Body.String())
	}
	call("GET", summary, "", "server-token", http.StatusOK)
	state.Enabled = false
	state.Stage = participant.StageCandidate
	store.SeedParticipant(state)
	refresh()
	call("GET", "/api/v1/shops/shop", "", "", http.StatusNotFound)
	call("GET", summary, "", "server-token", http.StatusNotFound)
}
