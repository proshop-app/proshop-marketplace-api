package promotion

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	app "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func TestPromotionMachineTokenAndTenant(t *testing.T) {
	store := fake.NewStore()
	id := "00000000-0000-0000-0000-000000000001"
	store.SeedPromotion(promotion.CampaignState{
		ID:       "00000000-0000-0000-0000-000000000001",
		TenantID: "t1",
		Version:  1,
		Status:   promotion.Draft,
	})
	service := app.NewService(store, fake.NewClock(time.Now()), &fake.IDs{}, fake.NewIndex(), app.Config{
		Location: time.UTC,
		Random:   fake.Random{},
	})
	h := &Handlers{service: service}
	for _, test := range []struct {
		token  string
		header string
		tenant string
		want   int
	}{
		{"", "Bearer secret", "t1", 404},
		{"secret", "", "t1", 401},
		{"secret", "Bearer wrong", "t1", 401},
		{"secret", "Bearer secret", "t2", 404},
		{"secret", "Bearer secret", "t1", 200},
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Marketplace-Money-Unit", "RUB")
		req.SetPathValue("id", id)
		req.SetPathValue("tenantId", test.tenant)
		req.Header.Set("Authorization", test.header)
		recorder := httptest.NewRecorder()
		ServerAPI(test.token, h.campaign)(recorder, req)
		if recorder.Code != test.want {
			t.Fatal(recorder.Code, recorder.Body.String())
		}
	}
}

func TestPromotionPauseAndBatch(t *testing.T) {
	store := fake.NewStore()
	store.SeedPromotion(promotion.CampaignState{
		ID:       "00000000-0000-0000-0000-000000000001",
		TenantID: "t1",
		Status:   promotion.Review,
		Version:  1,
	})
	service := app.NewService(
		store,
		fake.NewClock(time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)),
		&fake.IDs{},
		fake.NewIndex(),
		app.Config{Location: time.UTC, Random: fake.Random{}},
	)
	h := &Handlers{service: service}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"action":"pause","expectedVersion":1}`))
	req.Header.Set("X-Marketplace-Money-Unit", "RUB")
	req.SetPathValue("id", "00000000-0000-0000-0000-000000000001")
	recorder := httptest.NewRecorder()
	h.decide(recorder, req)
	if recorder.Code != 400 || !strings.Contains(recorder.Body.String(), "promotion.action_unsupported") {
		t.Fatal(recorder.Code, recorder.Body.String())
	}
	payload := `{"events":[{"kind":"view","promotionId":"00000000-0000-0000-0000-000000000001"}]}`
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(payload))
	recorder = httptest.NewRecorder()
	h.events(recorder, req)
	if recorder.Code != 400 {
		t.Fatal(recorder.Code)
	}
}

func TestPromotionTenantERIDForbidden(t *testing.T) {
	h, _, _ := promotionHTTPFixture()
	for _, marking := range []string{
		`{"erid":"value"}`,
		`{"erid":""}`,
		`{"erid":null}`,
	} {
		raw := `{"position":1,"marking":` + marking + `}`
		response := promotionRequest(h.create, http.MethodPost, "/campaigns", raw, "t1", "")
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "promotion.invalid") {
			t.Fatal(raw, response.Code, response.Body.String())
		}
	}
}

func TestPromotionReviseHTTP(t *testing.T) {
	store := fake.NewStore()
	state := promotion.CampaignState{
		ID:              "00000000-0000-0000-0000-000000000001",
		TenantID:        "t1",
		Status:          promotion.Rejected,
		RejectionReason: "Причина",
		Version:         1,
	}
	store.SeedPromotion(state)
	service := app.NewService(store, fake.NewClock(time.Now()), &fake.IDs{}, fake.NewIndex(), app.Config{
		Location: time.UTC,
		Random:   fake.Random{},
	})
	h := &Handlers{service: service}
	req := httptest.NewRequest(http.MethodPost, "/revise", strings.NewReader(`{"expectedVersion":1}`))
	req.Header.Set("X-Marketplace-Money-Unit", "RUB")
	req.SetPathValue("id", string(state.ID))
	req.SetPathValue("tenantId", "t1")
	recorder := httptest.NewRecorder()
	h.decide(recorder, req)
	if recorder.Code != 200 || !strings.Contains(recorder.Body.String(), `"status":"draft"`) {
		t.Fatal(recorder.Code, recorder.Body.String())
	}
}

func TestPromotionFundsError(t *testing.T) {
	for path, want := range map[string]string{
		"/api/v1/internal/tenants/t1/promotion/campaigns/id/submit": `"missingKopecks":20050`,
		"/api/v1/operator/promotion/campaigns/id/decisions":         `"missingRubles":200.5`,
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, path, nil)
		writeError(recorder, request, &promotion.FundsError{Missing: money.FromKopecks(20050)})
		body := recorder.Body.String()
		if recorder.Code != http.StatusConflict || !strings.Contains(body, want) ||
			!strings.Contains(body, "promotion.insufficient_funds") {
			t.Fatal(recorder.Code, body)
		}
	}
}
