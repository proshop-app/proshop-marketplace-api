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
}
