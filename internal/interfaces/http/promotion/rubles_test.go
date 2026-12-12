package promotion

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apppromotion "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func TestPromotionPublicRublesAndInternalKopecks(t *testing.T) {
	state := apppromotion.Campaign{CampaignState: promotion.CampaignState{
		Price:   money.FromKopecks(12345),
		Payment: promotion.Payment{Amount: money.FromKopecks(23456)},
	}}
	for _, tc := range []struct {
		path     string
		contains string
		absent   string
	}{
		{"/api/v1/operator/promotion/campaigns/id", `"priceRubles":123.45`, `"priceKopecks"`},
		{"/api/v1/internal/tenants/t1/promotion/campaigns/id", `"priceKopecks":12345`, `"priceRubles"`},
	} {
		request := httptest.NewRequest(http.MethodGet, tc.path, nil)
		raw, err := json.Marshal(campaignMoneyResponse(request, state))
		if err != nil || !strings.Contains(string(raw), tc.contains) || strings.Contains(string(raw), tc.absent) {
			t.Fatalf("контракт %s: %s, %v", tc.path, raw, err)
		}
	}
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/operator/promotion/campaigns/id/decisions",
		strings.NewReader(`{"action":"pay","payment":{"amountRubles":123.45}}`),
	)
	command, err := readPromotionDecision(httptest.NewRecorder(), request)
	if err != nil || command.Payment.AmountKopecks != 12345 {
		t.Fatalf("сумма команды не в копейках: %+v, %v", command, err)
	}
	request = httptest.NewRequest(
		http.MethodPost,
		"/api/v1/operator/promotion/campaigns/id/decisions",
		strings.NewReader(`{"payment":{"amountKopecks":12345}}`),
	)
	if _, err := readPromotionDecision(httptest.NewRecorder(), request); err == nil {
		t.Fatal("старое денежное поле принято публичной мутацией")
	}
}
