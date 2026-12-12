package checkout

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appdelivery "github.com/proshop-app/proshop-marketplace/internal/application/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
)

func TestQuoteRequiresCity(t *testing.T) {
	handler := &Handlers{}
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"carrier":"cdek","pickupPointCode":"p1"}`))
	request.SetPathValue("checkoutId", "00000000-0000-4000-8000-000000000001")
	response := httptest.NewRecorder()
	handler.Quote(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "delivery.invalid_city") {
		t.Fatal(response.Code, response.Body)
	}
}

func TestPickupQuotesRejectRepeatedTenantIDs(t *testing.T) {
	request := httptest.NewRequest(
		http.MethodPost,
		"/",
		strings.NewReader(
			`{"carrier":"cdek","pickupPointCode":"P1","city":"Город","tenantIds":["t1","t1"]}`,
		),
	)
	request.SetPathValue("checkoutId", "00000000-0000-4000-8000-000000000001")
	response := httptest.NewRecorder()
	handler := &Handlers{}
	handler.Quote(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatal(response.Code, response.Body)
	}
}

func pickupHTTP(t *testing.T) (*appdelivery.Service, *fake.Platform, *fake.Store) {
	t.Helper()
	store := fake.NewStore()
	platform := fake.NewPlatform()
	store.SeedTenant(participant.TenantState{TenantID: "t1", Status: participant.TenantActive})
	store.SeedParticipant(participant.State{
		TenantID: "t1",
		Stage:    participant.StageConnected,
		Enabled:  true,

		Delivery: participant.DeliverySettings{Regions: []string{"RU-AD"}, Carriers: []string{"cdek", "yandex"}},
	})
	platform.SetPickupPoints("t1", ports.PickupPoints{
		Available: true,
		Items: []delivery.PickupPoint{
			{
				Carrier:    "cdek",
				Code:       "p1",
				Name:       "Пункт",
				City:       "Город",
				Address:    "Адрес",
				RegionCode: "RU-AD",
				Location:   delivery.Location{Lat: 55, Lon: 37},
			},
		},
	})
	service := appdelivery.NewService(store, platform, fake.NewPickupCache(), appdelivery.Config{
		Attempts:     3,
		TTL:          time.Hour,
		QuoteTimeout: time.Second,
	})
	return service, platform, store
}
