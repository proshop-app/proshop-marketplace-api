package promotion

import (
	"errors"
	"net/http"
	"testing"

	apppromotion "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
)

func TestPromotionPatchDecodingContract(t *testing.T) {
	for _, tc := range []struct {
		name      string
		raw       string
		wantERID  bool
		wantError bool
	}{
		{name: "пустая правка", raw: `{}`},
		{name: "ERID null", raw: `{"marking":{"erid":null}}`, wantERID: true},
		{name: "ERID с другим регистром", raw: `{"marking":{"ERID":"новый"}}`},
		{name: "чужое поле", raw: `{"tenantId":"t1"}`, wantError: true},
		{name: "два значения", raw: `{} {}`, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			initial := apppromotion.CampaignInput{Title: "Кампания", Marking: promotion.Marking{ERID: "прежний"}}
			out, err := decodePromotion([]byte(tc.raw), initial, true)
			if tc.wantError {
				if !errors.Is(err, promotion.ErrInvalid) {
					t.Fatalf("ошибка = %v", err)
				}
				return
			}
			if err != nil || out.Title != initial.Title || out.ERIDSupplied != tc.wantERID {
				t.Fatalf("результат = %+v, ошибка = %v", out, err)
			}
		})
	}
}

func TestPromotionEditReadsBeforeValidatingChanges(t *testing.T) {
	h, _, _ := promotionHTTPFixture()
	response := promotionRequest(
		h.edit,
		http.MethodPatch,
		"/api/v1/operator/promotion/campaigns/1",
		`{"expectedVersion":1,"changes":{"unexpected":true}}`,
		"",
		"00000000-0000-4000-8000-000000000001",
	)
	if response.Code != http.StatusNotFound {
		t.Fatalf("ответ = %d %s", response.Code, response.Body)
	}
}
