package checkout_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
)

func TestCheckoutTrackingJSON(t *testing.T) {
	for _, tracking := range []*checkout.Tracking{
		nil,
		{Carrier: "carrier", Number: nil, URL: "https://example.test/123"},
	} {
		state := checkout.State{Groups: []checkout.Group{{TenantID: "t1", Tracking: tracking}}}
		body, err := toCheckoutJSON(state)
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), `"track":`) {
			t.Fatal("дублирующий формат track")
		}
		if tracking == nil && !strings.Contains(string(encoded), `"tracking":null`) {
			t.Fatal(string(encoded))
		}
		if tracking != nil && !strings.Contains(string(encoded), `"number":null`) {
			t.Fatal(string(encoded))
		}
	}
}
