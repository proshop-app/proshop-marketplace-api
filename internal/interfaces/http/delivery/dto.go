package delivery

import (
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

type cityPageJSON struct {
	Items []ports.CitySuggestion `json:"items"`
}

type carrierJSON struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type locationJSON struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

type pickupPointJSON struct {
	RegionCode string       `json:"regionCode"`
	Carrier    string       `json:"carrier"`
	Code       string       `json:"code"`
	Name       string       `json:"name"`
	Address    string       `json:"address"`
	City       string       `json:"city"`
	Location   locationJSON `json:"location"`
	Schedule   string       `json:"schedule"`
}
