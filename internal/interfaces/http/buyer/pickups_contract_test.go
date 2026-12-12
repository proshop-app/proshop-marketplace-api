package buyer

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
	appdelivery "github.com/proshop-app/proshop-marketplace/internal/application/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func TestProfilePickupContract(t *testing.T) {
	service, _, store := pickupHTTP(t)
	features := appbuyer.NewFeatures(store, nil, service)
	handler := &Handlers{service: features}
	for _, test := range []struct {
		body   string
		status int
		code   string
	}{
		{`{"pickupPoint":{"provider":"cdek","code":"p1"}}`, 400, "delivery.invalid_city"},
		{`{"pickupPoint":{"provider":"cdek","code":"p1","city":"Город"}}`, 200, "Адрес"},
		{`{"pickupPoint":{"provider":"cdek","code":"p1"}}`, 400, "delivery.invalid_city"},
		{`{"pickupPoint":{"provider":"cdek","code":"p1","city":""}}`, 400, "delivery.invalid_city"},
		{`{"pickupPoint":{"provider":"cdek","code":"changed"}}`, 400, "delivery.invalid_city"},
		{`{"pickupPoint":{"provider":"yandex","code":"p1"}}`, 400, "delivery.invalid_city"},
		{`{"pickupPoint":{"provider":"cdek","code":"unknown","city":"Город"}}`, 404, "delivery.pickup_point_not_found"},
	} {
		request := httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(test.body))
		request = httpkit.WithBuyer(request, ids.UUID("buyer"))
		response := httptest.NewRecorder()
		handler.patchProfile(response, request)
		if response.Code != test.status || !strings.Contains(response.Body.String(), test.code) {
			t.Fatal(response.Code, response.Body)
		}
	}
	_, err := features.Patch(context.Background(), "buyer", func(state buyer.ProfileState) (buyer.ProfileState, error) {
		state.PickupPoint.Code = "unknown"
		return state, nil
	})
	if !errors.Is(err, delivery.ErrPickupPointNotFound) {
		t.Fatal("изменение вложенного указателя обошло проверку", err)
	}
	profile, err := features.Profile(context.Background(), "buyer")
	if err != nil || profile.PickupPoint == nil || profile.PickupPoint.Code != "p1" ||
		profile.PickupPoint.City != "Город" {
		t.Fatal(profile, err)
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
