package http

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func TestPublicQuoteNeverDisclosesSellerCost(t *testing.T) {
	doc, _ := loadSpec(t)
	properties := doc.Components["schemas"]["Quote"].(map[string]any)["properties"].(map[string]any)
	for _, field := range []string{"cost", "subsidy"} {
		if _, found := properties[field]; found {
			t.Fatal("публичная схема раскрывает расход продавца", field)
		}
	}

	state := checkout.State{
		Groups: []checkout.Group{
			{
				Quote: &delivery.Quote{
					Status: delivery.QuoteAvailable,
					Cost:   money.FromKopecks(30000),

					MinDays: 2,
					MaxDays: 4,
				},
			},
		},
	}
	body, err := toCheckoutJSON(state)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, `"cost"`) || strings.Contains(text, `"subsidy"`) ||
		!strings.Contains(text, `"buyerCost":0.00`) || !strings.Contains(text, `"minDays":2`) {
		t.Fatal(text)
	}
}
